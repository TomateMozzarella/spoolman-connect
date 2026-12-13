<script>
  import { onMount } from 'svelte';
  import SpoolOption from './spool-option.js';
  import SpoolSummary from './spool-summary.js';
  import { defaultPickerLayout, groupPickerSpools } from './filament.js';
  import SpoolFilters from './spool-filters.js';
  import ConfirmAction from './confirm-action.js';
  import { parseFileRef, printDialogContext } from '@prusa/connect-ui/slots';
  import { checkFilament, colourGroup, filamentNeeds, groupPreflightResults, hexColour, matchesSpool, suggestSpools, toolLabel } from './filament.js';

  let { host, inventory, fileRef } = $props();
  const dialog = printDialogContext();
  const t = (key) => host.t(key);
  const format = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 });
  const grams = (value) => value === null ? '—' : `${format.format(value)} g`;
  let snapshot = $state({rows: [], spools: [], loading: true, connection: '', positionsError: false});
  let metadata = $state({loading: true, print: null});
  let policy = $state({material_warning: false, spool_suggestions: false});
  let editor = $state(null);
  let selectedSpool = $state(0);
  let confirmation = $state();
  let search = $state('');
  let saving = $state(false);
  let error = $state('');
  const usage = $derived(filamentNeeds(metadata.print));
  let onlyFavorites = $state(false);
  let material = $state('');
  let color = $state('');
  let vendor = $state('');
  const favorites = $derived(snapshot.favorites ?? []);
  const pickerLayout = $derived(snapshot.pickerLayout ?? defaultPickerLayout);
  const filteredSpools = $derived(snapshot.spools.filter(matchesSearch).sort((a,b) => a.id-b.id));

  function matchesSearch(spool) {
    const group = colourGroup(spool.filament?.color_hex);
    return (!pickerLayout.favorites || !onlyFavorites || favorites.includes(spool.id)) &&
      (!material || material === spool.filament?.material) && (!color || color === group) &&
      (!vendor || vendor === spool.filament?.vendor?.name) && matchesSpool(spool, search, t('color_' + group));
  }

  onMount(() => {
    void inventory.refresh();
    void inventory.call('print-policy').then((result) => { policy = result; }).catch(() => {});
    return inventory.subscribe((data) => { snapshot = data; });
  });

  function openPicker(device, index) {
    editor = JSON.stringify([device, index]);
    selectedSpool = 0;
    search = '';
    material = '';
    color = '';
    vendor = '';
    onlyFavorites = false;
    error = '';
  }

  async function assignSpool(position) {
    if (saving || !snapshot.spools.some((spool) => spool.id === selectedSpool) || selectedSpool === position.spool_id) return;
    const spool = selectedSpool;
    const activeEditor = editor;
    if (position.printing && position.spool_id &&
        (!await confirmation.ask(t('confirmSpoolChange')) || editor !== activeEditor || selectedSpool !== spool)) return;
    saving = true;
    error = '';
    try {
      await inventory.save(position, spool, false, false, '', 'preflight');
      editor = null;
    } catch (failure) {
      const code = failure.code?.split('/').at(-1);
      error = t(({PAUSE_REQUIRED: 'pauseRequired', NO_SWITCH_COUNTER: 'switchCounterUnavailable',
        CHANGE_BOOKING_REVIEW: 'changeBookingReview'})[code] ||
        (failure.status === 403 ? 'noPermission' : failure.status === 409 ? 'assignmentChanged' : 'writeError'));
    } finally {
      saving = false;
    }
  }

  $effect(() => {
    const file = parseFileRef(fileRef ?? '');
    editor = null;
    error = '';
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

<ConfirmAction {host} bind:this={confirmation} />

<section class="preflight" aria-label={t('preflightTitle')}>
  <h3>{t('preflightTitle')}</h3>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if metadata.loading || (snapshot.loading && snapshot.connection !== 'ready')}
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
      {@const results = checkFilament(usage.needed, positions, snapshot.spools)}
      {@const {review, ready} = groupPreflightResults(results, policy.material_warning)}
      <h4 class="printer-name">{positions[0]?.name || device}</h4>
      {@render tools(device, [...review, ...(results.length <= 3 ? ready : [])], results)}
      {#if results.length > 3 && ready.length}
        <details class="ready-tools">
          <summary>{t('preflightOtherTools')} ({ready.length}) · {t('preflightReady')}</summary>
          {@render tools(device, ready, results)}
        </details>
      {/if}
    {/each}
  {/if}
</section>

{#snippet tools(device, visible, results)}
  {#if visible.length}
      <ul class="tool-list">
        {#each visible as result (result.item.index)}
          {@const opened = editor === JSON.stringify([device, result.item.index])}
          {@const mismatch = policy.material_warning && result.materialMismatch}
          {@const review = result.status !== 'preflightEnough' || mismatch}
          <li class="tool">
            <SpoolSummary spool={result.spool} id={result.position?.spool_id}
              label={result.position ? toolLabel(t, result.position.tool) : `T${result.item.index}`} {t} showRest={false}>
              <div class="tool-choices">
                <span class="badge" class:review>{t(review ? 'preflightReview' : 'preflightReady')}</span>
                {#if result.position && !(result.position.pending_mm > 0) && snapshot.spools.length}
                  <button type="button" aria-expanded={opened} disabled={saving}
                    onclick={() => { if (opened) { editor = null; error = ''; } else openPicker(device, result.item.index); }}>
                    {t(opened ? 'closeSpoolPicker' : result.position.spool_id ? 'preflightChangeSpool' : 'chooseSpool')}
                  </button>
                {/if}
              </div>
            </SpoolSummary>
            <div class="estimate">
              <span>{t('preflightRequired')} <strong>{grams(result.required)}</strong></span>
              <span>{t('preflightAvailable')} <strong>{grams(result.available)}</strong></span>
              <span>{t('estimatedRemaining')} <strong>{result.status === 'preflightEnough' && result.total !== null ? '≈ ' + grams(result.available - result.total) : '—'}</strong></span>
            </div>
            {#if result.item.material || hexColour(result.item.colour)}
              <div class="muted">{t('slicerRequirement')}: {result.item.material || '—'}
                {#if hexColour(result.item.colour)} · {@render swatch(result.item.colour)} {t('color_' + colourGroup(result.item.colour))}{/if}
              </div>
            {/if}
            {#if result.total !== null && result.required !== null && result.total !== result.required}
              <div class="muted">{t('preflightCombined')} {grams(result.total)}</div>
            {/if}
            {#if review}
              <div class="issues">
                {#if result.status !== 'preflightEnough'}<div>{t(result.status)}</div>{/if}
                {#if mismatch}<div>{t('preflightMaterialMismatch')} {result.item.material} → {result.spool.filament.material}</div>{/if}
              </div>
            {/if}
            {#if result.position && !(result.position.pending_mm > 0) && snapshot.spools.length}
              {#if opened}
                {@const suggestions = policy.spool_suggestions ? suggestSpools(result, results, filteredSpools, favorites, pickerLayout) : []}
                {@const chosen = filteredSpools.find((spool) => spool.id === selectedSpool)}
                {@const otherGroups = groupPickerSpools(filteredSpools.filter((spool) => !suggestions.includes(spool)), favorites, pickerLayout)}
                <div class="picker">
                  <label>{t('preflightSpoolSearch')}
                    <input type="search" bind:value={search} disabled={saving} placeholder={t('preflightSpoolSearchHint')} />
                  </label>
                  <SpoolFilters {t} spools={snapshot.spools} disabled={saving} showFavorites={pickerLayout.favorites}
                    bind:material bind:color bind:vendor bind:onlyFavorites />
                  <!-- svelte-ignore a11y_no_noninteractive_tabindex (Allow keyboard users to scroll results.) -->
                  <div class="spool-results" role="region" aria-label={t('pickerResults')} tabindex="0">
                    {#each [...(suggestions.length ? [{label:'preflightSuggestions',items:suggestions}] : []), ...otherGroups] as group (group.label)}
                      {#if group.label !== 'all' || suggestions.length || otherGroups.length > 1}<strong>{t(group.label)}</strong>{/if}
                      {#each group.items as spool (spool.id)}
                        <SpoolOption {spool} disabled={saving || spool.id === result.position.spool_id}
                          favorite={pickerLayout.favorites && favorites.includes(spool.id)}
                          selected={selectedSpool === spool.id} onclick={() => { selectedSpool = spool.id; }} />
                      {/each}
                    {/each}
                    {#if !filteredSpools.length}<p role="status">{t('preflightNoSpoolMatches')}</p>{/if}
                  </div>
                  <div class="actions">
                    <button type="button" disabled={saving} onclick={() => { editor = null; error = ''; }}>{t('cancel')}</button>
                    <button type="button" class="primary" disabled={saving || !chosen || selectedSpool === result.position.spool_id}
                      onclick={() => assignSpool(result.position)}>{t('assign')}</button>
                  </div>
                </div>
              {/if}
            {/if}
          </li>
        {/each}
      </ul>
  {/if}
{/snippet}

{#snippet swatch(value)}
  {#if hexColour(value)}<span class="swatch" aria-hidden="true" style:background={hexColour(value)}></span>{/if}
{/snippet}

<style>
  .preflight { border-block-start: 1px solid var(--border, #888); padding-top: .65rem; }
  h3, h4, p { margin: 0 0 .4rem; }
  .printer-name { font-size: .82rem; }
  .tool-list { list-style: none; padding: 0; margin: 0 0 .55rem; display: grid; gap: .4rem; }
  .ready-tools { margin-bottom: .55rem; border: 1px solid var(--border, #888); border-radius: .45rem; padding: .45rem .6rem; }
  .ready-tools summary { cursor: pointer; font-size: .82rem; font-weight: 650; }
  .ready-tools .tool-list { margin: .45rem 0 0; }
  .tool { border: 1px solid var(--border, #888); border-radius: .45rem; padding: .5rem .6rem; font-size: .82rem; }
  .muted { color: var(--muted-foreground, inherit); }
  .badge { display:inline-grid; place-items:center; border-radius:.35rem; padding:.3rem .6rem; font-size:inherit; font-weight:650; background:#358b6333; }
  .badge.review { background: #da96293b; }
  .issues { margin-top: .25rem; border-inline-start: 2px solid #c28b42; padding-inline-start: .4rem; }
  .picker { border-block-start: 1px solid var(--border, #888); margin-top: .5rem; padding-top: .5rem; }
  .tool-choices { display:flex; flex-wrap:wrap; align-items:center; gap:.45rem; }
  .tool-choices :is(.badge,button) { box-sizing:border-box; height:2rem; line-height:1.2; font-size:.82rem; }
  .spool-results { display:grid; align-content:start; gap:.3rem; height:clamp(7rem,25dvh,12rem); overflow:auto; scrollbar-width:none; padding:.15rem; margin:.45rem 0; }
  .actions { display:flex; flex-wrap:wrap; justify-content:flex-end; align-items:center; gap:.45rem; }
  .picker label { display: grid; gap: .25rem; margin-bottom: .35rem; }
  .swatch { display: inline-block; vertical-align: -.1em; width: .8em; height: .8em; border: 1px solid var(--border, #888); border-radius: 50%; }
  button, input { color: inherit; background: var(--surface, Canvas); border: 1px solid var(--border, #888);
    border-radius: .35rem; padding: .3rem .45rem; max-width: 100%; }
  button.primary { background:#ff733e; color:#201008; border-color:#ff733e; font-weight:600; }
  button:disabled { opacity: .55; }
  .estimate { display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:.55rem; margin:.65rem 0 .45rem; }
  .estimate > span { display:grid; gap:.25rem; align-content:start; padding-top:.5rem; border-top:1px solid var(--border,#888); color:var(--muted-foreground,inherit); overflow-wrap:anywhere; }
  .estimate strong { color:var(--foreground,inherit); font-size:.91rem; font-variant-numeric:tabular-nums; }
</style>
