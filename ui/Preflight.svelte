<script>
  import { onMount } from 'svelte';
  import ConfirmAction from './confirm-action.js';
  import { parseFileRef, printDialogContext } from '@prusa/connect-ui/slots';
  import { checkFilament, colourGroup, filamentNeeds, groupPreflightResults, hexColour, matchesSpool, suggestSpools, toolLabel } from './filament.js';

  let { host, inventory, fileRef } = $props();
  const dialog = printDialogContext();
  const t = (key) => host.t(key);
  const format = new Intl.NumberFormat(undefined, { maximumFractionDigits: 3 });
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
  const filteredSpools = $derived(snapshot.spools.filter(matchesSearch));

  function matchesSearch(spool) {
    return matchesSpool(spool, search, t('color_' + colourGroup(spool.filament.color_hex)));
  }

  function spoolOption(spool) {
    return `#${spool.id} ${spool.filament.name} · ${spool.filament.material || '—'} · ${grams(spool.remaining_weight ?? null)}`;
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
            <div class="tool-heading">
              <strong>{result.position ? toolLabel(t, result.position.tool) : `T${result.item.index}`}</strong>
              <span class="badge" class:review>{t(review ? 'preflightReview' : 'preflightReady')}</span>
            </div>
            <div class="tool-summary">
              <span class="roll-name">
                {#if result.position?.spool_id}#{result.position.spool_id} {result.spool?.filament.name ?? ''}
                {:else}{t('unassigned')}{/if}
              </span>
              <span>{t('preflightRequired')} {grams(result.required)} · {t('preflightAvailable')} {grams(result.available)}</span>
            </div>
            {#if hexColour(result.item.colour)}
              <div class="muted">{t('preflightFileColour')} {@render swatch(result.item.colour)}
                {t('color_' + colourGroup(result.item.colour))}</div>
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
                {@const suggestions = policy.spool_suggestions ? suggestSpools(result, results, filteredSpools) : []}
                {@const chosen = snapshot.spools.find((spool) => spool.id === selectedSpool)}
                <div class="picker">
                  <label>{t('preflightSpoolSearch')}
                    <input type="search" bind:value={search} disabled={saving} placeholder={t('preflightSpoolSearchHint')} />
                  </label>
                  {#if suggestions.length}
                    <div class="suggestions">
                      <strong>{t('preflightSuggestions')}</strong>
                      <div class="suggestion-options">
                        {#each suggestions as spool (spool.id)}
                          <button type="button" disabled={saving} aria-pressed={selectedSpool === spool.id}
                            onclick={() => { selectedSpool = spool.id; }}>
                            {@render swatch(spool.filament.color_hex)} #{spool.id} {spool.filament.name} · {grams(spool.remaining_weight)}
                          </button>
                        {/each}
                      </div>
                    </div>
                  {/if}
                  <label>{t('preflightSpoolFor')} {toolLabel(t, result.position.tool)}
                    <select bind:value={selectedSpool} disabled={saving}>
                      <option value={0}>{t('chooseSpool')}</option>
                      {#if chosen && !matchesSearch(chosen)}
                        <option value={chosen.id}>{spoolOption(chosen)}</option>
                      {/if}
                      {#each filteredSpools as spool (spool.id)}
                        <option value={spool.id} disabled={spool.id === result.position.spool_id}>
                          {spoolOption(spool)}
                        </option>
                      {/each}
                    </select>
                  </label>
                  {#if !filteredSpools.length}<p role="status">{t('preflightNoSpoolMatches')}</p>{/if}
                  <div class="actions">
                    <button type="button" disabled={saving || !chosen || selectedSpool === result.position.spool_id}
                      onclick={() => assignSpool(result.position)}>{t('assign')}</button>
                    <button type="button" disabled={saving} onclick={() => { editor = null; error = ''; }}>{t('cancel')}</button>
                  </div>
                </div>
              {:else}
                <button class="manual" type="button" disabled={saving} onclick={() => openPicker(device, result.item.index)}>
                  {t(result.position.spool_id ? 'preflightChangeSpool' : 'chooseSpool')}
                </button>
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
  .tool-heading, .tool-summary { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .2rem .5rem; }
  .tool-summary, .muted { color: var(--muted-foreground, inherit); }
  .tool-summary { margin-top: .15rem; }
  .roll-name { overflow-wrap: anywhere; min-width: 0; }
  .badge { border-radius: .25rem; padding: .08rem .35rem; font-size: .72rem; font-weight: 650; background: #358b6333; }
  .badge.review { background: #da96293b; }
  .issues { margin-top: .25rem; border-inline-start: 2px solid #c28b42; padding-inline-start: .4rem; }
  .picker { border-block-start: 1px solid var(--border, #888); margin-top: .5rem; padding-top: .5rem; }
  .manual { margin-top: .4rem; }
  .suggestions { display: grid; gap: .25rem; margin-bottom: .5rem; }
  .suggestion-options, .actions { display: flex; flex-wrap: wrap; align-items: center; gap: .3rem; }
  .suggestion-options button[aria-pressed="true"] { outline: 1px solid currentColor; outline-offset: -1px; }
  .picker label { display: grid; gap: .25rem; margin-bottom: .35rem; }
  .swatch { display: inline-block; vertical-align: -.1em; width: .8em; height: .8em; border: 1px solid var(--border, #888); border-radius: 50%; }
  button, select, input { color: inherit; background: var(--surface, Canvas); border: 1px solid var(--border, #888);
    border-radius: .35rem; padding: .3rem .45rem; max-width: 100%; }
  button:disabled { opacity: .55; }
</style>
