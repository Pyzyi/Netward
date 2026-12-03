#!/usr/bin/env bash
# Run by the security scan when the released image or the source has a known
# vulnerability. It moves Go to the newest patch release of the current minor
# version and every module with a fixed vulnerability to the fixed version,
# then writes a patch release (VERSION, notes, changelog) for CI to publish.
# Outputs: release=true|false, version=x.y.z
set -euo pipefail
out=${GITHUB_OUTPUT:-/dev/null}
tmp=$(mktemp -d)

cur=$(tr -d ' \n\r' < VERSION)
if ! git rev-parse -q --verify "refs/tags/v$cur" >/dev/null; then
  echo "::error::VERSION $cur on main is not released yet; release it first, then run the security scan again"
  exit 1
fi

# 1. Go itself: newest patch release of the minor version in go.mod.
go_old=$(go mod edit -json | jq -r '.Toolchain // empty | ltrimstr("go")')
[ -n "$go_old" ] || go_old=$(go mod edit -json | jq -r '.Go')
minor=$(cut -d. -f1,2 <<<"$go_old")
go_new=$(curl -fsSL 'https://go.dev/dl/?mode=json' |
  jq -r --arg p "go$minor." '[.[] | select(.stable) | .version | select(startswith($p))] | first // empty | ltrimstr("go")')
if [ -n "$go_new" ] && [ "$go_new" != "$go_old" ] &&
   [ "$(printf '%s\n%s\n' "$go_old" "$go_new" | sort -V | tail -1)" = "$go_new" ]; then
  # The build image must carry the same Go version (it builds with GOTOOLCHAIN=local).
  ref="golang:${go_new}-alpine"
  digest=$(docker buildx imagetools inspect "$ref" --format '{{json .Manifest}}' | jq -r .digest)
  [[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || { echo "::error::no image $ref yet; the next run tries again"; exit 1; }
  sed -i -E "s#golang:[0-9.]+-alpine@sha256:[0-9a-f]{64}#${ref}@${digest}#" Dockerfile
  go mod edit -toolchain="go$go_new"
  echo "Go $go_old -> $go_new ($digest)"
fi

# 2. Modules: every vulnerable module to the version that fixes it.
go install golang.org/x/vuln/cmd/govulncheck@latest
"$(go env GOPATH)/bin/govulncheck" -scan module -format json ./... > "$tmp/vulns.json" || true
jq -r 'select(.finding != null) | .finding | select(.fixed_version != null and .fixed_version != "") |
  [.trace[0].module, .fixed_version, .osv] | @tsv' "$tmp/vulns.json" | sort -u > "$tmp/findings.tsv"
cut -f3 "$tmp/findings.tsv" | sort -u | paste -sd, - | sed 's/,/, /g' > "$tmp/ids"
for mod in $(cut -f1 "$tmp/findings.tsv" | sort -u); do
  case $mod in stdlib|toolchain) continue ;; esac
  fixed=$(awk -F'\t' -v m="$mod" '$1 == m {print $2}' "$tmp/findings.tsv" | sort -V | tail -1)
  echo "$mod -> $fixed"
  go get "$mod@$fixed"
done
go mod tidy

# 3. Anything to release? Compared with the last release, not with main:
#    a fix that is already on main but not yet released counts as well.
if git diff --quiet "v$cur" -- go.mod go.sum Dockerfile; then
  echo "::warning::No fixed version is available yet for the reported vulnerabilities; nothing to release."
  echo "release=false" >> "$out"
  exit 0
fi

# 4. What changed, for the notes: Go and every module with another version.
git show "v$cur:go.mod" > "$tmp/old.mod"
oldgo=$(go mod edit -json "$tmp/old.mod" | jq -r '.Toolchain // .Go | ltrimstr("go")')
newgo=$(go mod edit -json | jq -r '.Toolchain // .Go | ltrimstr("go")')
go mod edit -json "$tmp/old.mod" | jq -r '.Require[] | "\(.Path)\t\(.Version)"' | sort > "$tmp/old.tsv"
go mod edit -json | jq -r '.Require[] | "\(.Path)\t\(.Version)"' | sort > "$tmp/new.tsv"
en=() de=()
if [ "$oldgo" != "$newgo" ]; then
  en+=("- **Go $newgo** instead of $oldgo.")
  de+=("- **Go $newgo** statt $oldgo.")
fi
while IFS=$'\t' read -r path ver; do
  was=$(awk -F'\t' -v m="$path" '$1 == m {print $2}' "$tmp/old.tsv")
  [ "$was" != "$ver" ] || continue
  if [ -n "$was" ]; then
    en+=("- **$path ${ver#v}** instead of ${was#v}.")
    de+=("- **$path ${ver#v}** statt ${was#v}.")
  else
    en+=("- **$path ${ver#v}** (new).")
    de+=("- **$path ${ver#v}** (neu).")
  fi
done < "$tmp/new.tsv"
if [ ${#en[@]} -eq 0 ]; then
  en+=("- Build components updated.")
  de+=("- Bauwerkzeuge aktualisiert.")
fi
ids=$(cat "$tmp/ids")

IFS=. read -r ma mi pa <<<"$cur"
new="$ma.$mi.$((pa + 1))"
today=$(date -u +%F)
summary="Security update: $(printf '%s\n' "${en[@]}" | sed -E 's/^- \*\*([^*]+)\*\*.*/\1/' | paste -sd, - | sed 's/,/, /g')."
sh scripts/bump-version.sh "$new" "$summary"

{
  echo "## Netward $new – Security update"
  echo
  echo "*Deutsch weiter unten.*"
  echo
  echo "The daily security check found known vulnerabilities in components Netward is built with. This release was"
  echo "built automatically with the fixed versions. No other changes, no database change."
  echo
  echo "### Fixed"
  echo
  printf '%s\n' "${en[@]}"
  [ -z "$ids" ] || { echo; echo "Advisories: $ids"; }
  echo
  echo "### Updating"
  echo
  echo '- **Docker Compose:** `docker compose pull && docker compose up -d`'
  echo "- **ZimaOS / CasaOS:** set the image tag in the app settings to \`$new\` and save."
  echo '- **Unraid:** *Check for updates*. **TrueNAS:** edit the app and save.'
  echo
  echo '---'
  echo
  echo "## Netward $new – Sicherheitsupdate"
  echo
  echo "Die tägliche Sicherheitsprüfung hat bekannte Lücken in Bausteinen gefunden, mit denen Netward gebaut wird. Diese"
  echo "Version wurde automatisch mit den behobenen Versionen gebaut. Sonst keine Änderungen, keine Änderung an der Datenbank."
  echo
  echo "### Behoben"
  echo
  printf '%s\n' "${de[@]}"
  [ -z "$ids" ] || { echo; echo "Sicherheitsmeldungen: $ids"; }
  echo
  echo "### Aktualisieren"
  echo
  echo '- **Docker Compose:** `docker compose pull && docker compose up -d`'
  echo "- **ZimaOS / CasaOS:** In den Einstellungen der App beim Image \`$new\` eintragen und speichern."
  echo '- **Unraid:** „Nach Updates suchen“. **TrueNAS:** App bearbeiten und speichern.'
  echo
  echo 'Das Image ist für `linux/amd64` und `linux/arm64` gebaut und mit cosign signiert.'
} > "docs/releases/v$new.md"

# The changelog entry goes above the newest one.
{
  echo "## $new – $today"
  echo
  echo "### Sicherheit"
  echo "- Automatisches Sicherheitsupdate.${ids:+ Behebt $ids.}"
  printf '  %s\n' "${de[@]}" | sed 's/^  - /  - /'
  echo
} > "$tmp/entry.md"
awk -v f="$tmp/entry.md" '!done && /^## / { while ((getline l < f) > 0) print l; done = 1 } { print }' CHANGELOG.md > "$tmp/cl.md"
mv "$tmp/cl.md" CHANGELOG.md

{ echo "release=true"; echo "version=$new"; } >> "$out"
echo "release $new prepared"
