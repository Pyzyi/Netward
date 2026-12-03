<script lang="ts">
  import Dialog from './Dialog.svelte';
  import ReleaseNotes from './ReleaseNotes.svelte';
  import { dateLong, t } from '../i18n.svelte';
  import type { UpdateStatus } from '../types';

  let { open = $bindable(false), status }: { open?: boolean; status: UpdateStatus } = $props();
  const releases = $derived(status.releases ?? []);
  const day = (ms: number) => dateLong(new Date(ms).toISOString().slice(0, 10));
</script>

<Dialog bind:open title={t('update.title', { v: status.latest ?? '' })} width={640}>
  <div class="body">
    <p class="muted">{t('update.installed', { v: status.current })}</p>
    {#each releases as r (r.version)}
      <section>
        <header>
          <h3>Netward {r.version}</h3>
          {#if r.security}<span class="badge warn">{t('update.security')}</span>{/if}
          {#if r.date}<span class="faint small">{day(r.date)}</span>{/if}
        </header>
        {#if r.notes}<ReleaseNotes notes={r.notes} />{/if}
        <a class="small" href={r.url} target="_blank" rel="noopener noreferrer">{t('update.github')}</a>
      </section>
    {:else}
      {#if status.url}<a href={status.url} target="_blank" rel="noopener noreferrer">{t('update.github')}</a>{/if}
    {/each}
    <div class="howto">
      <p class="label">{t('settings.updates.how')}</p>
      <p class="small">{t('settings.updates.howZima')}</p>
      <pre class="mono">docker compose pull
docker compose up -d</pre>
      <p class="hint">{t('settings.updates.keep')}</p>
    </div>
  </div>
</Dialog>

<style>
  .body {
    display: grid;
    gap: 18px;
  }
  .body > p {
    margin: 0;
  }
  section {
    display: grid;
    gap: 8px;
    padding-bottom: 16px;
    border-bottom: 1px solid var(--border);
  }
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
  h3 {
    margin: 0;
    font-size: 16px;
  }
  .howto {
    display: grid;
    gap: 6px;
  }
  .howto p {
    margin: 0;
  }
  pre {
    margin: 0;
    padding: 10px 12px;
    background: var(--surface-2);
    border: 1px solid var(--border);
    border-radius: 4px;
    font-size: 13px;
    overflow-x: auto;
  }
  a {
    text-decoration: underline;
  }
  .small {
    font-size: 13px;
  }
</style>
