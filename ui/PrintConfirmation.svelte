<script>
  import { onMount, tick } from 'svelte';
  import { toolLabel, colourGroup, matchesSpool, defaultPickerLayout, groupPickerSpools } from './filament.js';
  import SpoolFilters from './spool-filters.js';
  import SpoolOption from './spool-option.js';
  import SpoolSummary from './spool-summary.js';

  let { host, inventory, details, finish } = $props();
  let dialog;
  let cancelButton;
  const t = (key) => host.t(key);
  let tools = $state([]);
  let spools = $state([]);
  let editor = $state('');
  let selected = $state(0);
  let search = $state('');
  let busy = $state(false);
  let error = $state('');
  let uncertain = $state(false);
  let inventoryUnavailable = $state(false);
  let favorites = $state([]);
  let onlyFavorites = $state(false);
  let material = $state('');
  let color = $state('');
  let vendor = $state('');
  let pickerLayout = $state(defaultPickerLayout);
  let searchInput = $state();
  const options = $derived(spools.filter((spool) => !spool.archived &&
    (!pickerLayout.favorites || !onlyFavorites || favorites.includes(spool.id)) &&
    (!material || material === spool.filament?.material) &&
    (!color || color === colourGroup(spool.filament?.color_hex)) &&
    (!vendor || vendor === spool.filament?.vendor?.name) &&
    matchesSpool(spool, search, t('color_' + colourGroup(spool.filament?.color_hex))))
    .sort((a,b) => a.id-b.id));
  const groups = $derived(groupPickerSpools(options, favorites, pickerLayout));

  async function loadTools() {
    const device = details.tools[0]?.device;
    const [positions, stock] = await Promise.all([inventory.call('positions'), inventory.call('spools')]);
    tools = positions.filter((row) => row.device === device && row.tool)
      .map((row) => ({...row, spool:stock.find((spool) => spool.id === row.spool_id && !spool.archived)}));
    spools = stock;
    inventoryUnavailable = false;
    uncertain = false;
  }

  async function choose(tool) {
    if (busy) return;
    editor = tool.tool;
    search = '';
    material = '';
    color = '';
    vendor = '';
    onlyFavorites = false;
    selected = 0;
    error = '';
    busy = true;
    try {
      await loadTools();
      selected = tools.find((row) => row.tool === editor)?.spool_id || 0;
    } catch {
      error = t('printerFileInventoryUnavailable');
      uncertain = true;
    } finally { busy = false; }
    await tick();
    searchInput?.focus();
  }

  async function saveSpool() {
    const tool = tools.find((row) => row.tool === editor);
    if (busy || uncertain || !tool || !options.some((spool) => spool.id === selected) ||
        tool.spool_id === selected || tool.pending_mm > 0) return;
    busy = true;
    error = '';
    try {
      await inventory.save(tool, selected, false);
      await loadTools();
      editor = '';
    } catch (failure) {
      const code = failure.code?.split('/').at(-1);
      error = t(({PAUSE_REQUIRED:'pauseRequired', NO_SWITCH_COUNTER:'switchCounterUnavailable',
        CHANGE_BOOKING_REVIEW:'changeBookingReview'})[code] ||
        (failure.status === 403 ? 'noPermission' : failure.status === 409 ? 'assignmentChanged' : 'writeError'));
      try { await loadTools(); }
      catch { uncertain = true; }
    } finally { busy = false; }
  }

  onMount(() => {
    const unsubscribe = inventory.subscribe((data) => {
      favorites = data.favorites ?? [];
      pickerLayout = data.pickerLayout ?? defaultPickerLayout;
    });
    tools = details.tools;
    inventoryUnavailable = Boolean(details.inventoryUnavailable);
    if (host.signal.aborted) {
      finish(false);
      return unsubscribe;
    }
    try {
      dialog.showModal();
      cancelButton.focus();
    } catch {
      finish(false);
    }
    return unsubscribe;
  });
</script>

<dialog bind:this={dialog} aria-labelledby="spoolman-confirm-print-title"
  oncancel={(event) => { if (busy) event.preventDefault(); }}
  onclose={() => finish(dialog.returnValue === 'print')}>
  <header>
    <div class="print-heading">
      <div>
        <h2 id="spoolman-confirm-print-title">{t('confirmPrinterFileTitle')}</h2>
        <p class="file-source">{[tools[0]?.name, t('printerFileSource')].filter(Boolean).join(' · ')}</p>
      </div>
      <button type="button" class="dismiss" aria-label={t('close')} disabled={busy} onclick={() => dialog.close('cancel')}>✕</button>
    </div>
    <div class="file-card"><span aria-hidden="true">▤</span><strong class="filename">{details.filename}</strong></div>
  </header>
  <div class="content">
    {#if inventoryUnavailable}<p class="warning">{t('printerFileInventoryUnavailable')}</p>{/if}
    {#if tools.length}
      <h3>{t('assignedFilament')}</h3>
      <ul>
        {#each tools as tool (tool.tool)}
          <li>
            <div class="summary">
              <SpoolSummary spool={tool.spool} id={tool.spool_id} label={toolLabel(t, tool.tool)} {t}>
                {#if editor === tool.tool}
                  <button type="button" disabled={busy} onclick={() => editor = ''}>{t('closeSpoolPicker')}</button>
                {:else}
                  <button type="button" disabled={busy || tool.pending_mm > 0} onclick={() => choose(tool)}>{t(tool.spool_id ? 'changeSpool' : 'chooseSpool')}</button>
                {/if}
              </SpoolSummary>
            </div>
            {#if tool.pending_mm > 0}<span class="pending warning">{t('preflightPending')}</span>{/if}
            {#if editor === tool.tool}
              <div class="picker">
                <input type="search" bind:this={searchInput} aria-label={t('preflightSpoolSearch')} bind:value={search} placeholder={t('preflightSpoolSearchHint')} disabled={busy} />
                <SpoolFilters {t} {spools} disabled={busy} showFavorites={pickerLayout.favorites} bind:material bind:color bind:vendor bind:onlyFavorites />
                <!-- svelte-ignore a11y_no_noninteractive_tabindex (Allow keyboard users to scroll results.) -->
                <div class="spool-options" role="region" aria-label={t('pickerResults')} tabindex="0">
                  {#each groups as group (group.label)}
                    {#if group.label !== 'all' || groups.length > 1}<strong>{t(group.label)}</strong>{/if}
                    {#each group.items as spool (spool.id)}
                      <SpoolOption {spool} favorite={pickerLayout.favorites && favorites.includes(spool.id)} selected={selected === spool.id}
                        disabled={busy || uncertain} onclick={() => selected = spool.id} />
                    {/each}
                  {/each}
                  {#if !options.length}<p role="status">{t('preflightNoSpoolMatches')}</p>{/if}
                </div>
                {#if error}<p role="alert">{error}</p>{/if}
                <div class="picker-actions">
                  <p class="tracking-help">{t('printerFileAssignmentSaved')}</p>
                  <button type="button" disabled={busy} onclick={() => editor = ''}>{t('cancel')}</button>
                  {#if uncertain}
                    <button type="button" disabled={busy} onclick={() => choose(tool)}>{t('retry')}</button>
                  {:else}
                    <button type="button" class="primary" disabled={busy || !selected || selected === tool.spool_id || !options.some((spool) => spool.id === selected) || tool.pending_mm > 0} onclick={saveSpool}>{t('assign')}</button>
                  {/if}
                </div>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {:else}
      <p class="warning">{t('confirmMissing')}</p>
    {/if}
    <aside class="check-limit">
      <span aria-hidden="true">ⓘ</span>
      <div><strong>{t('unavailableRequirement')}</strong><p>{t('printerFileCheckLimit')}</p></div>
    </aside>
    <details class="tracking-notes">
      <summary>{t('trackingDetails')}</summary>
      <p>{t('printerFileTracking')}</p>
    </details>
  </div>
  <form method="dialog">
    <button bind:this={cancelButton} value="cancel" disabled={busy}>{t('cancel')}</button>
    <button class="primary" value="print" disabled={busy || uncertain || Boolean(editor)}>{t('confirmPrinterFileStart')}</button>
  </form>
</dialog>

<style>
  dialog { position: fixed; inset: 0; margin: auto; box-sizing: border-box;
    width: min(32rem, calc(100% - 2rem)); max-height: calc(100dvh - 2rem);
    padding: 1.15rem; border: 1px solid var(--border, #777); border-radius: .75rem;
    background: var(--background, Canvas); color: var(--foreground, CanvasText); }
  dialog[open] { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; gap: .85rem; }
  dialog::backdrop { background: #0009; }
  h2, p { margin: 0; }
  h2 { font-size: 1.2rem; font-weight: 700; }
  .filename { overflow-wrap:anywhere; margin-top:.3rem; font-size:.875rem; opacity:.8; }
  .content { overflow: auto; }
  .content > p { margin-bottom: .65rem; }
  ul { list-style: none; margin: 0; padding: 0; border: 1px solid var(--border, #777); border-radius: .45rem; }
  li { display:grid; grid-template-columns:minmax(0,1fr) auto; gap:.45rem .65rem; padding:.65rem .75rem; overflow-wrap:anywhere; }
  .pending { grid-column:1 / -1; }
  .picker { grid-column:1 / -1; display:grid; gap:.5rem; padding-top:.2rem; min-width:0; }
  .picker input { box-sizing:border-box; width:100%; min-width:0; padding:.4rem; font:inherit; font-size:.85rem; border:1px solid var(--border,#777); border-radius:.35rem; }
  .picker-actions { display:flex; flex-wrap:wrap; justify-content:flex-end; gap:.5rem; }
  .picker-actions p { flex:1 1 11rem; align-self:center; font-size:.75rem; }
  .picker-actions button { padding:.3rem .5rem; font-size:.85rem; }
  button:disabled { opacity:.5; }
  .tracking-help { font-size:.9rem; opacity:.85; }
  .tracking-notes { margin-top:.65rem; font-size:.8rem; opacity:.8; }
  .tracking-notes summary { cursor:pointer; }
  .tracking-notes p { margin:.4rem 0 .1rem; line-height:1.45; }
  li + li { border-top: 1px solid var(--border, #777); }
  .warning { font-weight: 650; }
  form { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: .5rem; }
  button { border: 1px solid var(--border, #777); border-radius: .35rem; padding: .45rem .7rem; font-weight: 600; }
  button.primary { background: #ff733e; color: #201008; border-color: #ff733e; }
  .summary { grid-column:1 / -1; }
  .print-heading { display:flex; align-items:start; justify-content:space-between; gap:.7rem; }
  .print-heading .dismiss { flex:none; }
  .file-source { margin-top:.3rem; font-size:.84rem; opacity:.72; }
  .file-card { display:flex; align-items:center; gap:.7rem; border:1px solid var(--border,#777); border-radius:.45rem; margin-top:.9rem; padding:.65rem .75rem; background:var(--muted,transparent); }
  .file-card > span { flex:none; opacity:.7; font-size:1.55rem; }
  .file-card .filename { margin:0; opacity:1; }
  .content h3 { margin:.25rem 0 .55rem; font-size:.94rem; }
  .check-limit { display:flex; gap:.55rem; margin-top:.75rem; padding:.6rem .7rem; border:1px solid var(--border,#888); border-radius:.4rem; background:var(--muted,transparent); font-size:.8rem; }
  .check-limit p { margin-top:.25rem; opacity:.82; }
  .spool-options { display:grid; align-content:start; gap:.35rem; height:clamp(7rem,25dvh,12rem); overflow:auto; scrollbar-width:none; padding:.1rem; }
  .spool-options > strong { font-size:.8rem; opacity:.8; }
  .picker { margin-top:.3rem; padding-top:.7rem; border-top:1px solid var(--border,#777); }
  form { border-top:1px solid var(--border,#777); padding-top:.75rem; }
  dialog { width:min(39rem, calc(100% - 2rem)); }
</style>
