<script lang="ts">
  import { parse, pickLang, type Inline } from '../releasenotes';
  import { i18n } from '../i18n.svelte';

  let { notes }: { notes: string } = $props();
  const blocks = $derived(parse(pickLang(notes, i18n.lang)));
</script>

{#snippet line(parts: Inline[])}
  {#each parts as p, i (i)}
    {#if p.t === 'b'}<strong>{p.v}</strong>
    {:else if p.t === 'i'}<em>{p.v}</em>
    {:else if p.t === 'code'}<code>{p.v}</code>
    {:else if p.t === 'link'}<a href={p.href} target="_blank" rel="noopener noreferrer">{p.v}</a>
    {:else}{p.v}{/if}
  {/each}
{/snippet}

<div class="notes">
  {#each blocks as b, i (i)}
    {#if b.t === 'h'}
      <h4>{@render line(b.v)}</h4>
    {:else if b.t === 'p'}
      <p>{@render line(b.v)}</p>
    {:else if b.t === 'ul'}
      <ul>
        {#each b.items as it, j (j)}<li>{@render line(it)}</li>{/each}
      </ul>
    {:else}
      <pre class="mono">{b.v}</pre>
    {/if}
  {/each}
</div>

<style>
  .notes {
    display: grid;
    gap: 8px;
    font-size: 14px;
    line-height: 1.5;
  }
  h4 {
    margin: 6px 0 0;
    font-size: 13px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-2);
  }
  p,
  ul {
    margin: 0;
  }
  ul {
    padding-left: 20px;
    display: grid;
    gap: 4px;
  }
  a {
    text-decoration: underline;
  }
  code {
    font-family: var(--mono);
    font-size: 12.5px;
    padding: 1px 4px;
    border-radius: 3px;
    background: var(--surface-2);
  }
  pre {
    margin: 0;
    padding: 8px 10px;
    background: var(--surface-2);
    border: 1px solid var(--border);
    border-radius: 4px;
    font-size: 13px;
    overflow-x: auto;
  }
</style>
