package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/Pyzyi/Netward/internal/auth"
	"github.com/Pyzyi/Netward/internal/config"
	"github.com/Pyzyi/Netward/internal/monitor"
	"github.com/Pyzyi/Netward/internal/notify"
	"github.com/Pyzyi/Netward/internal/store"
	"github.com/Pyzyi/Netward/internal/update"
)

func TestRandomPassword(t *testing.T) {
	re := regexp.MustCompile(`^[a-zA-Z2-9]{4}(-[a-zA-Z2-9]{4}){3}$`)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		p := RandomPassword()
		if !re.MatchString(p) || seen[p] {
			t.Fatalf("bad or repeated password %q", p)
		}
		seen[p] = true
		if err := auth.CheckPassword("admin", p); err != nil {
			t.Fatalf("generated password violates policy: %v", err)
		}
	}
}

func TestLoadSettingsRepairsAndFillsDefaults(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// An old version stored fewer fields and an invalid interval.
	_ = st.SetSetting(ctx, "settings", json.RawMessage(`{"networkName":"Zuhause","scanInterval":5}`))
	s, err := LoadSettings(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if s.NetworkName != "Zuhause" || s.ScanInterval != config.Defaults().ScanInterval || s.Validate() != nil {
		t.Fatalf("unexpected settings %+v (valid: %v)", s, s.Validate())
	}
}

func TestResetFiles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	env := config.Env{DataDir: dir}
	st, err := store.Open(ctx, DBPath(env))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	old, _ := auth.HashPassword(ctx, "Altes-Passwort-123")
	u, _ := st.CreateFirstUser(ctx, "admin", old)

	_ = os.WriteFile(filepath.Join(dir, "reset-password"), nil, 0o600)
	if err := handleResetFiles(ctx, env, st, log); err != nil {
		t.Fatal(err)
	}
	u2, _ := st.GetUser(ctx, u.ID)
	if u2.PasswordHash == old {
		t.Fatal("password not reset")
	}
	if _, err := os.Stat(filepath.Join(dir, "reset-password")); !os.IsNotExist(err) {
		t.Fatal("trigger file not removed")
	}

	_ = os.WriteFile(filepath.Join(dir, "factory-reset"), nil, 0o600)
	if err := handleResetFiles(ctx, env, st, log); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.UserCount(ctx); n != 0 {
		t.Fatal("factory reset kept the account")
	}
}

func TestSeedDemo(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := SeedDemo(ctx, st); err != nil {
		t.Fatal(err)
	}
	devs, _ := st.ListDevices(ctx)
	if len(devs) != len(demoDevices) {
		t.Fatalf("seeded %d devices, want %d", len(devs), len(demoDevices))
	}
	// Seeding twice must not duplicate anything.
	if err := SeedDemo(ctx, st); err != nil {
		t.Fatal(err)
	}
	devs2, _ := st.ListDevices(ctx)
	if len(devs2) != len(devs) {
		t.Fatal("demo data duplicated")
	}
}

func TestSeedDemoEnglish(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := SeedDemoLang(ctx, st, "en"); err != nil {
		t.Fatal(err)
	}
	devs, _ := st.ListDevices(ctx)
	names := map[string]string{}
	for _, d := range devs {
		names[d.Name] = d.Location
	}
	if loc, ok := names["Living room TV"]; !ok || loc != "Living room" {
		t.Fatalf("English names missing: %v", names)
	}
	if _, ok := names["Fernseher Wohnzimmer"]; ok {
		t.Fatal("German name in the English demo")
	}
	if DemoWLANLang("en").APs[1].Name != "Upstairs repeater" {
		t.Fatal("repeater not renamed")
	}
	if DemoWLANLang("de").APs[1].Name != "Repeater OG" {
		t.Fatal("German demo changed")
	}
}

func TestAdoptOldDB(t *testing.T) {
	dir := t.TempDir()
	env := config.Env{DataDir: dir}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, f := range []string{"netzwart.db", "netzwart.db-wal"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	AdoptOldDB(env, log)
	if b, err := os.ReadFile(DBPath(env)); err != nil || string(b) != "netzwart.db" {
		t.Fatalf("database not taken over: %v %q", err, b)
	}
	if _, err := os.Stat(DBPath(env) + "-wal"); err != nil {
		t.Fatal("WAL file not taken over")
	}
	// An existing netward.db is never replaced.
	_ = os.WriteFile(filepath.Join(dir, "netzwart.db"), []byte("old"), 0o600)
	AdoptOldDB(env, log)
	if b, _ := os.ReadFile(DBPath(env)); string(b) != "netzwart.db" {
		t.Fatal("existing database replaced")
	}
}

type notes struct{ got []notify.Event }

func (n *notes) Notify(e notify.Event) { n.got = append(n.got, e) }

func TestAnnounceUpdateOncePerVersion(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "u.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mon, err := monitor.New(ctx, st, nil, notify.Discard{}, config.Defaults(), log)
	if err != nil {
		t.Fatal(err)
	}
	n := &notes{}
	u := update.Status{Enabled: true, Current: "0.5.0", Latest: "0.5.1", Available: true, Security: true,
		Releases: []update.Release{{Version: "0.5.1", Security: true}}}
	announceUpdate(ctx, st, mon, n, u, log)
	announceUpdate(ctx, st, mon, n, u, log) // the daily check finds the same version again
	if len(n.got) != 1 || n.got[0].Kind != notify.KindUpdate || n.got[0].Severity != "warning" || n.got[0].Data["version"] != "0.5.1" {
		t.Fatalf("notifications %+v", n.got)
	}
	u.Latest, u.Security, u.Releases = "0.6.0", false, []update.Release{{Version: "0.6.0"}, {Version: "0.5.1"}}
	announceUpdate(ctx, st, mon, n, u, log)
	if len(n.got) != 2 || n.got[1].Severity != "info" {
		t.Fatalf("notifications %+v", n.got)
	}
	evs, err := st.ListEvents(ctx, store.EventQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range evs {
		if e.Kind == notify.KindUpdate {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("%d update events", count)
	}
}

func TestSubscribeUpdatesOnce(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sec := &store.Channel{Name: "a", Kind: "ntfy", Config: json.RawMessage(`{}`), Events: []string{notify.KindSecurity}, Enabled: true}
	other := &store.Channel{Name: "b", Kind: "ntfy", Config: json.RawMessage(`{}`), Events: []string{notify.KindDeviceNew}, Enabled: true}
	for _, c := range []*store.Channel{sec, other} {
		if err := st.SaveChannel(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := subscribeUpdates(ctx, st); err != nil {
		t.Fatal(err)
	}
	a, _ := st.GetChannel(ctx, sec.ID)
	b, _ := st.GetChannel(ctx, other.ID)
	if !slices.Contains(a.Events, notify.KindUpdate) || slices.Contains(b.Events, notify.KindUpdate) {
		t.Fatalf("events %v / %v", a.Events, b.Events)
	}
	// The user unticks it; a restart must not tick it again.
	a.Events = []string{notify.KindSecurity}
	_ = st.SaveChannel(ctx, &a)
	if err := subscribeUpdates(ctx, st); err != nil {
		t.Fatal(err)
	}
	if a, _ = st.GetChannel(ctx, sec.ID); slices.Contains(a.Events, notify.KindUpdate) {
		t.Fatalf("subscribed again: %v", a.Events)
	}
}
