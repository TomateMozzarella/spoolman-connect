<script>
  import { onMount } from 'svelte';
  import { parseFileRef, printDialogContext } from '@prusa/connect-ui/slots';
  import { checkFilament, filamentNeeds } from './filament.js';

  let { host, inventory, fileRef } = $props();
  const dialog = printDialogContext();
  const t = (key) => host.t(key);
  const format = new Intl.NumberFormat(undefined, { maximumFractionDigits: 3 });
  const grams = (value) => value === null ? '—' : `${format.format(value)} g`;
  function toolLabel(id) {
    const [head, ...slots] = id.split('.').map((number) => Number(number) + 1);
    return [`${t('tool')} ${head}`, ...slots.map((slot) => `${t('slot')} ${slot}`)].join(' · ');
  }
  let snapshot = $state({rows: [], spools: [], loading: true, connection: '', positionsError: false});
  let metadata = $state({loading: true, print: null});
  const usage = $derived(filamentNeeds(metadata.print));

  onMount(() => {
    void inventory.refresh();
    return inventory.subscribe((data) => { snapshot = data; });
  });

  $effect(() => {
    const file = parseFileRef(fileRef ?? '');
    let current = true;
    metadata = {loading: Boolean(file), print: null};
    if (file) {
      host.client.statStorageEntry({path: {storage: file.storage}, query: {path: file.path}}, host.signal)
        .then(({print}) => { if (current) metadata = {loading: false, print}; })
        .catch(() => { if (current) metadata = {loading: false, print: null}; });
    }
    return () => { current = false; };
  });
</script>

<section class="preflight" aria-label={t('preflightTitle')}>
  <h3>{t('preflightTitle')}</h3>
  {#if metadata.loading || snapshot.loading}
    <p role="status">{t('preflightLoading')}</p>
  {:else if snapshot.positionsError || snapshot.connection !== 'ready'}
    <p>{t('preflightInventoryUnavailable')}</p>
  {:else if !usage.needed.length}
    <p>{t('preflightMetadataUnavailable')}</p>
  {:else if !dialog.selected.length}
    <p>{t('preflightSelectPrinter')}</p>
  {:else}
    {#if usage.incomplete}<p>{t('preflightMetadataUnavailable')}</p>{/if}
    {#each dialog.selected as device (device)}
      {@const positions = snapshot.rows.filter((row) => row.device === device)}
      <h4>{positions[0]?.name || device}</h4>
      <ul>
        {#each checkFilament(usage.needed, positions, snapshot.spools) as result (result.item.index)}
          <li>
            <strong>T{result.item.index}{result.position ? ` → ${toolLabel(result.position.tool)}` : ` `}</strong>
            {#if result.item.material} · {result.item.material}{/if}
            {#if result.position?.spool_id} · #{result.position.spool_id} {result.spool?.filament.name ?? ''}{/if}
            <div>{t('preflightRequired')} {grams(result.required)} · {t('preflightAvailable')} {grams(result.available)}</div>
            {#if result.total !== null && result.required !== null && result.total !== result.required}
              <div>{t('preflightCombined')} {grams(result.total)}</div>
            {/if}
            <span class:warning={result.status !== 'preflightEnough'}>{t(result.status)}</span>
          </li>
        {/each}
      </ul>
    {/each}
  {/if}
</section>

<style>
  .preflight { padding: .75rem 0; border-block-start: 1px solid var(--border, #888); }
  h3, h4, p { margin: 0 0 .4rem; }
  ul { list-style: none; padding: 0; margin: 0 0 .65rem; }
  li { padding: .4rem 0; border-block-end: 1px solid var(--border, #888); }
  .warning { font-weight: 650; }
</style>
