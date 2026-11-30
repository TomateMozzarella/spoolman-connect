<script>
  import { onMount } from 'svelte';
  import { toolLabel } from './filament.js';
  import { spoolNeg, spoolPos } from './spool-art.js';

  let { host, inventory, deviceId } = $props();
  let data = $state({ rows: [], spools: [], positionsError: false, connection: '' });
  const t = (key) => host.t(key);
  const order = new Intl.Collator(undefined, {numeric:true});
  const rows = $derived(data.rows.filter((row) => row.device === deviceId && row.tool)
    .sort((a, b) => order.compare(a.tool, b.tool)));
  const spools = $derived(new Map(data.spools.map((spool) => [spool.id, spool])));
  const visible = $derived(rows.slice(0, 5));
  const href = (tool) => `/m/${encodeURIComponent(host.namespace)}/spools?${new URLSearchParams(
    tool ? {printer: deviceId, tool} : {printer: deviceId},
  )}`;
  const toolNumber = (tool) => tool.split('.').map((value) => Number(value) + 1).join('·');
  function spoolColor(spool) {
    const hex = spool?.filament.color_hex?.replace(/^#/, '');
    return /^[0-9a-f]{6}$/i.test(hex ?? '') ? `#${hex}` : 'currentColor';
  }
  onMount(() => inventory.subscribe((snapshot) => { data = snapshot; }));
</script>

{#if !data.positionsError && data.connection === 'ready' && rows.length}
  <ul class:compact={rows.length > 1} aria-label={t('loadedSpools')}>
    {#each visible as row (row.tool)}
      {@const spool = spools.get(row.spool_id)}
      {@const name = row.spool_id ? spool?.filament.name || `#${row.spool_id}` : t('unassigned')}
      {@const label = `${toolLabel(t, row.tool)} · ${name}`}
      <li>
        <a href={href(row.tool)} title={label} aria-label={label} style:--material-colour={spoolColor(spool)}>
          <span class="mini-spool" class:empty={!row.spool_id} aria-hidden="true">
            <span class="light">{@html spoolPos}</span>
            <span class="dark">{@html spoolNeg}</span>
          </span>
          <span>{toolNumber(row.tool)}</span>
        </a>
      </li>
    {/each}
    {#if rows.length > visible.length}
      <li><a href={href()} title={t('allPrinterTools')} aria-label={t('allPrinterTools')}>+{rows.length - visible.length}</a></li>
    {/if}
  </ul>
{/if}

<style>
  ul { list-style: none; margin: 0; padding: 0; display: flex; gap: .35em; min-width: 0; }
  li { min-width: 0; }
  /* The printer title also covers the card as a link. Keep each tool clickable. */
  a { position: relative; z-index: 1; color: inherit; display: flex; height: 1lh; align-items: center; gap: .28em;
    box-sizing: border-box; padding-inline: .3em; border-radius: .3em;
    background: color-mix(in srgb, var(--material-colour, currentColor) 18%, transparent); text-decoration: none; }
  a:hover, a:focus-visible { text-decoration: underline; }
  a:focus-visible { outline: 1px solid currentColor; outline-offset: -1px; }
  .compact li { flex: 0 0 auto; }
  .mini-spool { display: inline-flex; flex: none; width: 1em; height: 1.15em; color: inherit; }
  .mini-spool span { width: 100%; height: 100%; }
  .mini-spool.empty { opacity: .4; }
  .light, :global(.dark) .dark { display: block; }
  .dark, :global(.dark) .light { display: none; }
</style>
