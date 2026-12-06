<script>
  import { spoolPos, spoolNeg } from './spool-art.js';
  import { colourGroup, hexColour, toolLabel as formatToolLabel } from './filament.js';
  import { onMount, tick } from 'svelte';

  let { host, inventory, deviceId = '' } = $props();
  const t = (key) => host.t(key);
  let data = $state({rows: [], spools: [], loading: true, connection: '', positionsError: false});
  let { rows, spools, loading, connection, positionsError } = $derived(data);
  let saving = $state(false);
  let writeError = $state('');
  let confirming = $state('');
  let bookingSpool = $state(0);
  let bookingTool = $state('');
  let bookingDialog = $state();
  let search = $state('');
  let pickerKey = $state('');
  let quickDevice = $state('');
  let pickerSearch = $state('');
  let pickerInput = $state();
  let pickerActions = $state();
  let details = $state();
  let detailId = $state(0);
  let canEdit = $state(false);
  let editLocation = $state('');
  let editWeight = $state();
  let originalLocation = $state('');
  let originalWeight = $state();
  let editingSpool = $state(false);
  let editError = $state('');
  let selection = $state('');
  let printerChoice = $state('');
  let filters = $state({material:'', color:'', vendor:'', location:''});
  let assignmentFilter = $state('');
  let order = $state('id');
  let descending = $state(false);
  let visible = $derived(deviceId ? rows.filter((row) => row.device === deviceId) : rows);
  let bookingRow = $derived(rows.find((row) => keyOf(row) === bookingTool));
  const pendingSpoolID = $derived(bookingRow?.pending_spool_id || bookingRow?.spool_id);
  const pendingSpoolName = $derived(spools.find((spool) => spool.id === pendingSpoolID)?.filament.name);
  let openUsage = $derived(bookingRow ? usageEntries(bookingRow) : []);
  let printers = $derived([...Map.groupBy(visible, (row) => row.device).values()]);
  let activeTools = $derived(printers.find((group) => group[0].device === printerChoice) ?? printers[0] ?? []);
  let selectedTool = $derived(activeTools.find((row) => keyOf(row) === selection) ?? activeTools[0]);
  let placements = $derived(Map.groupBy(rows.filter((row) => row.spool_id > 0), (row) => row.spool_id));
  let targets = $derived(activeTools.filter((row) => row.tool && row.pending_mm <= 0));
  let target = $derived(selectedTool?.tool && selectedTool.pending_mm <= 0 ? selectedTool : null);
  let linkedPositionOpened = false;
  $effect(() => {
    if (deviceId || linkedPositionOpened || loading || connection !== 'ready') return;
    const query = new URLSearchParams(window.location.search);
    const linkedTool = query.get('tool');
    const row = rows.find((row) => row.device === query.get('printer') && (!linkedTool || row.tool === linkedTool));
    if (!row) return;
    linkedPositionOpened = true;
    printerChoice = row.device;
    selection = keyOf(row);
    if (linkedTool && row.pending_mm <= 0) void chooseFor(row, false, true);
  });
  let detail = $derived(spools.find((spool) => spool.id === detailId));
  let related = $derived(detail ? spools.filter((spool) => detail.filament.id ? spool.filament.id === detail.filament.id : spool.id === detailId) : []);
  let pickerResults = $derived(spools.filter((spool) => (!quickDevice || !placements.has(spool.id)) &&
      spoolLabel(spool).toLowerCase().includes(pickerSearch.trim().toLowerCase()))
    .sort((a,b) => collator.compare(a.filament.name, b.filament.name) || a.id - b.id));
  let inventoryError = $derived(t(data.upstream ? 'networkHelp' : 'inventoryError'));
  const settingsHref = () => `/settings/extensions/${encodeURIComponent(host.namespace)}`;
  const field = {
    material: (spool) => spool.filament.material,
    color: (spool) => colorGroup(spool),
    vendor: (spool) => spool.filament.vendor?.name,
    location: (spool) => spool.location,
  };
  const collator = new Intl.Collator(undefined, {numeric:true, sensitivity:'base'});
  const printDate = new Intl.DateTimeFormat(undefined, {dateStyle:'short', timeStyle:'short'});
  const usageLength = new Intl.NumberFormat(undefined, {maximumFractionDigits:2});
  const pendingReasons = {
    connection_interrupted: 'pendingConnectionInterrupted',
    timeout: 'pendingTimeout',
    local_save: 'pendingLocalSave',
  };
  let filterOptions = $derived(Object.keys(field).map((key) => ({
    key, options: [...new Set(spools.map(field[key]).filter(Boolean))]
      .map((value) => ({value, label: key === 'color' ? t('color_' + value) : value}))
      .sort((a, b) => collator.compare(a.label, b.label)),
  })));
  let filtered = $derived(spools.filter((spool) =>
    spoolLabel(spool).toLowerCase().includes(search.trim().toLowerCase()) &&
    (!assignmentFilter || placements.has(spool.id) === (assignmentFilter === 'assigned')) &&
    Object.keys(field).every((key) => !filters[key] || filters[key] === field[key](spool))
  ).sort((a, b) => {
    if (order === 'weight' && (a.remaining_weight == null || b.remaining_weight == null)) {
      return Number(a.remaining_weight == null) - Number(b.remaining_weight == null) || a.id - b.id;
    }
    const compare = order === 'weight' ? a.remaining_weight - b.remaining_weight :
      order === 'id' ? a.id - b.id : collator.compare(
        order === 'name' ? a.filament.name : field[order](a) || '',
        order === 'name' ? b.filament.name : field[order](b) || '',
      );
    return (descending ? -compare : compare) || a.id - b.id;
  }));

  function keyOf(row) { return JSON.stringify([row.device, row.tool]); }

  function usageEntries(row) {
    return [...Object.entries(row.open_prints ?? {}).sort(([a], [b]) => b.localeCompare(a)),
      ...(row.unassigned_mm > 0 ? [['', { mm: row.unassigned_mm }]] : [])];
  }

  async function showBookings(row) {
    bookingTool = keyOf(row);
    confirming = '';
    bookingSpool = 0;
    writeError = '';
    await tick();
    bookingDialog.showModal();
  }

  function placementLabel(spool) {
    return placements.get(spool.id)?.map((row) => `${row.name || row.device} · ${toolLabel(row.tool)}`).join(', ') || t('notAssigned');
  }

  function nextFree(device, exclude = '') {
    return rows.find((row) => row.device === device && row.tool && !row.spool_id && !row.pending_mm && keyOf(row) !== exclude);
  }

  function changeSort(key) {
    descending = order === key ? !descending : false;
    order = key;
  }

  function dismissPickerOutside(event) {
    if (!pickerKey || !pickerActions || event.composedPath().includes(pickerActions.parentElement)) return;
    pickerKey = '';
    quickDevice = '';
  }

  async function chooseFor(row, quick = false, scroll = false) {
    quickDevice = quick ? row.device : '';
    selection = keyOf(row);
    if (pickerKey === selection && !quick) {
      pickerKey = '';
      return;
    }
    pickerKey = selection;
    pickerSearch = '';
    await tick();
    if (scroll) pickerInput?.scrollIntoView?.({ block: 'nearest' });
    pickerInput?.focus();
  }

  async function showDetails(spool) {
    detailId = spool.id;
    canEdit = false;
    editError = '';
    editLocation = originalLocation = spool.location || '';
    editWeight = originalWeight = spool.remaining_weight ?? undefined;
    await tick();
    details.showModal();
    const policy = await inventory.call('inventory-policy').catch(() => null);
    if (detailId === spool.id) canEdit = policy?.edit === true;
  }

  async function editInventory(archive = false) {
    if (editingSpool || !canEdit || !detail) return;
    const spoolId = detail.id;
    const changes = {};
    if (archive) {
      if (!window.confirm(t('confirmArchive'))) return;
      changes.archived = true;
    } else {
      if (editLocation !== originalLocation) changes.location = editLocation;
      if (editWeight !== originalWeight && editWeight !== undefined) changes.remaining_weight = editWeight;
      if (!Object.keys(changes).length) return;
    }
    editingSpool = true;
    editError = '';
    try {
      await inventory.editSpool(spoolId, changes);
      if (detailId !== spoolId) return;
      if (archive) details.close();
      else {
        originalLocation = editLocation;
        originalWeight = editWeight;
      }
    } catch (error) {
      if (detailId !== spoolId) return;
      const code = error.code?.split('/').at(-1);
      editError = t(({SPOOL_IN_USE: 'archiveInUse', INVALID_WEIGHT: 'invalidWeight',
        INVENTORY_PERMISSION: 'noInventoryPermission'})[code] || 'writeError');
    } finally {
      editingSpool = false;
    }
  }

  function dismissOnBackdrop(event) {
    const dialog = event.currentTarget;
    if (event.target !== dialog || event.button !== 0) return;
    const box = dialog.getBoundingClientRect();
    if (event.clientX < box.left || event.clientX > box.right ||
        event.clientY < box.top || event.clientY > box.bottom) dialog.close();
  }

  function printerArt(row) {
    const label = [row.model, row.name].filter(Boolean).join(' ').toLowerCase().replace(/[^a-z0-9]/g, '');
    const model = label.includes('coreonel') ? 'core_one_l' : label.includes('coreone') ? 'core_one' :
      ['mk4s','mk4','mk39s','mk39','mk35s','mk35','mk3s','mk3','mini','xl','ht90'].find((value) => label.includes(value)) || 'unknown';
    return `/img/printers/${model}.svg`;
  }

  function weight(value) {
    return value == null ? '—' : `${Math.round(value)} g`;
  }

  function facts(filament) {
    return [
      ['material', filament.material], ['vendor', filament.vendor?.name], ['color', filament.color_hex],
      ['diameter', filament.diameter != null && `${filament.diameter} mm`],
      ['density', filament.density != null && `${filament.density} g/cm³`],
      ['nozzle', filament.settings_extruder_temp != null && `${filament.settings_extruder_temp} °C`],
      ['bed', filament.settings_bed_temp != null && `${filament.settings_bed_temp} °C`], ['article', filament.article_number],
    ].filter(([, value]) => value);
  }

  async function save(row, spool, resolve = false, book = false, print = '') {
    if (saving) return;
    if (!resolve && !book && row.spool_id && row.printing && row.spool_id !== spool &&
        !window.confirm(t('confirmSpoolChange'))) return;
    saving = true;
    writeError = '';
    try {
      await inventory.save(row, spool, resolve, book, print);
      if (resolve && bookingDialog?.open) bookingDialog.close();
      confirming = '';
      const next = !book && spool > 0 && quickDevice === row.device && pickerKey === keyOf(row) && nextFree(row.device, keyOf(row));
      if (next) await chooseFor(next, true);
      else {
        pickerKey = '';
        quickDevice = '';
      }
    } catch (error) {
      writeError = t(error.code === 'spoolman-connect/CHANGE_BOOKING_REVIEW' ? 'changeBookingReview' :
        error.code === 'spoolman-connect/PAUSE_REQUIRED' ? 'pauseRequired' :
        error.code === 'spoolman-connect/NO_SWITCH_COUNTER' ? 'switchCounterUnavailable' :
        error.code === 'spoolman-connect/BOOKING_REVIEW' ? 'bookingReview' :
        error.status === 403 ? 'noPermission' : error.status === 409 ? 'assignmentChanged' : 'writeError');
    } finally {
      saving = false;
    }
  }

  async function releaseAll(name, assigned) {
    if (saving || positionsError || assigned.length === 0 || !window.confirm(`${name}\n\n${t('confirmReleaseAll')}`)) return;
    saving = true;
    writeError = '';
    try {
      if (await inventory.clearAssignments(assigned)) writeError = t('partiallyReleased');
    } catch {
      writeError = t('writeError');
    } finally {
      saving = false;
    }
  }

  function selectTarget(key) {
    selection = key;
    if (pickerKey !== key) {
      pickerKey = '';
      quickDevice = '';
    }
  }

  function selectPrinter(device) {
    printerChoice = device;
    selectTarget('');
  }

  function spoolLabel(spool) {
    return [`#${spool.id}`, spool.filament.vendor?.name, spool.filament.name, spool.filament.material,
      t('color_' + colorGroup(spool)), spool.filament.color_hex, spool.location].filter(Boolean).join(' · ');
  }

  function toolLabel(tool) {
    return formatToolLabel(t, tool);
  }

  function color(spool) {
    return hexColour(spool.filament.color_hex) || 'var(--muted-foreground, #888)';
  }

  function colorGroup(spool) {
    return colourGroup(spool.filament.color_hex);
  }

  onMount(() => inventory.subscribe((snapshot) => { data = snapshot; }));
</script>

<svelte:window onpointerdown={dismissPickerOutside} />
<section class="workspace">
  <header>
    <h1>Spoolman Connect</h1>
    {#if connection === 'ready' || spools.length}
      <button type="button" onclick={() => inventory.refresh()} disabled={loading || saving}>{t('refresh')}</button>
    {/if}
  </header>
  {#if loading && !connection}
    <div class="notice initial-load" role="status">{t('loading')}<progress aria-label={t('loading')}></progress></div>
  {:else if connection === 'unconfigured' || connection === 'invalid'}
    <div class="notice">
      <h2>{t(connection === 'invalid' ? 'invalidTitle' : 'setupTitle')}</h2>
      <p>{t('setupHelp')}</p>
      <a class="action primary" href={settingsHref()}>{t('openSettings')}</a>
    </div>
  {:else if connection === 'unavailable' && !spools.length}
    <div class="notice" role="alert">
      <h2>{t('unavailable')}</h2>
      <p>{inventoryError}</p>
      <div class="actions">
        <button type="button" class="primary" onclick={() => inventory.refresh()}>{t('retry')}</button>
        <a class="action" href={settingsHref()}>{t('openSettings')}</a>
      </div>
    </div>
  {:else if connection === 'ready' || spools.length}
    {#if connection === 'unavailable'}<p class="notice" role="status">{t('cached')}</p>{/if}
    {#if positionsError}<p role="alert">{t('positionsError')}</p>{/if}
    {#if writeError}<p role="alert">{writeError}</p>{/if}
    <div class="inventory-header">
      <h2>{t('assignments')}</h2>
      {#if printers.length > 1}
        <label>{t('printer')}
          <select class="printer-select" value={activeTools[0]?.device} onchange={(event) => selectPrinter(event.currentTarget.value)} disabled={saving}>
            {#each printers as group (group[0].device)}
              <option value={group[0].device}>{group[0].name || group[0].device}</option>
            {/each}
          </select>
        </label>
      {/if}
    </div>
    {#if !positionsError && visible.length === 0}<p class="muted">{t('empty')}</p>{/if}
    <div class="printers" role="region" aria-label={t('assignments')}>
      {#each activeTools.length ? [activeTools] : [] as tools (tools[0].device)}
        {@const printer = tools[0]}
        {@const firstFree = nextFree(printer.device)}
        {@const releasable = tools.filter((tool) => tool.tool && tool.spool_id && !tool.pending_mm && !tool.printing)}
        <section class="printer">
          <div class="printer-heading">
            <img src={printerArt(printer)} alt="" width="76" height="76" />
            <h3>{printer.name || printer.device}</h3>
            {#if tools.filter((tool) => tool.tool).length > 1}
              <button type="button" disabled={!firstFree || saving || positionsError || connection !== 'ready'}
                onclick={() => firstFree && chooseFor(firstFree, true)}>{t('quickAssign')}</button>
              <button type="button" disabled={!releasable.length || saving || positionsError || connection !== 'ready'}
                onclick={() => releaseAll(printer.name || printer.device, releasable)}>{t('releaseAll')}</button>
            {/if}
          </div>
          <div class="printer-tools">
          <div class="cards" class:compact={tools.length > 1}>
      {#each tools as row (keyOf(row))}
        {@const key = keyOf(row)}
        {@const selected = spools.find((spool) => spool.id === row.spool_id)}
        <article class:target-tool={target && keyOf(target) === key}>
          <div class="tool-head">
            <h4>{row.tool ? toolLabel(row.tool) : t('noTools')}</h4>
          </div>
          <div class="spool-face">
            {@render spoolArt(selected ? color(selected) : 'var(--border, #888)')}
            <strong>{selected?.filament.name || (row.spool_id ? `#${row.spool_id}` : t('unassigned'))}</strong>
            <span class="muted">{selected ? [selected.filament.vendor?.name, selected.filament.material].filter(Boolean).join(' · ') || '—' : '—'}</span>
            <span class="spool-weight">{weight(selected?.remaining_weight)}</span>
          </div>
          {#if row.tool && row.pending_mm > 0}
            <div class="pending-banner">
              <div><strong>{t('pendingPaused')}</strong>
                <span>{usageLength.format(row.pending_mm)} mm · #{row.pending_spool_id || row.spool_id}</span>
              </div>
              <button type="button" onclick={() => showBookings(row)}>{t('reconcile')}</button>
            </div>
          {:else}
            <p class:available={row.connected && row.has_odometer} class="tracking">{!row.connected ? t('offline') : row.has_odometer ? t('counter') : t('noCounter')}</p>
            {#if row.tool}
            {@const openCount = Object.keys(row.open_prints ?? {}).length + Number(row.unassigned_mm > 0)}
            {#if openCount}
              <button class="open-usage-button" type="button" onclick={() => showBookings(row)}>{t('openUsage')} ({openCount})</button>
            {/if}
            <div class="card-actions">
              <button type="button" aria-expanded={pickerKey === key} onclick={() => chooseFor(row)} disabled={saving || positionsError || connection !== 'ready'}>{t(row.spool_id ? 'changeSpool' : 'chooseSpool')}</button>
              <button class="release-button" type="button" onclick={() => save(row, 0)}
                disabled={!row.spool_id || saving || positionsError || connection !== 'ready'}>{t('unassign')}</button>
              {#if pickerKey === key}
                <div class="picker" bind:this={pickerActions} aria-label={t('chooseSpool')}>
                  {#if quickDevice === row.device}
                    <div class="quick-status"><strong>{t('quickAssign')}</strong>
                      <button type="button" onclick={() => { pickerKey = ''; quickDevice = ''; }}>{t('close')}</button>
                    </div>
                  {/if}
                  <label>{t('search')}<input type="search" bind:this={pickerInput} bind:value={pickerSearch} /></label>
                  <ul class="options">
                    {#each pickerResults as spool (spool.id)}
                      <li><button type="button" onclick={() => save(row, spool.id)} disabled={saving || row.spool_id === spool.id || connection !== 'ready'}>
                        <span><span class="swatch" style:background={color(spool)}></span>{spool.filament.name} <small>#{spool.id}</small></span>
                        <small>{row.spool_id === spool.id ? t('assigned') : placements.has(spool.id) ? placementLabel(spool) : weight(spool.remaining_weight)}</small>
                      </button></li>
                    {:else}
                      <li class="muted">{t('noResults')}</li>
                    {/each}
                  </ul>
                </div>
              {/if}
            </div>
            {/if}
          {/if}
        </article>
      {/each}
          </div>
          </div>
        </section>
      {/each}
    </div>
      <div class="inventory-header">
        <div><h2>{t('inventory')}</h2><span class="muted">{spools.length} {t('reels')}</span></div>
        {#if targets.length}
          <label class="target">{t('target')}
            <select value={target ? keyOf(target) : ''} onchange={(event) => selectTarget(event.currentTarget.value)} disabled={saving}>
              {#if !target}<option value="" disabled>{t('selectTarget')}</option>{/if}
              {#each targets as row (keyOf(row))}
                <option value={keyOf(row)}>{row.name || row.device} · {toolLabel(row.tool)}</option>
              {/each}
            </select>
          </label>
        {/if}
      </div>
      <div class="filters">
        <label>{t('search')}<input type="search" placeholder={t('search')} bind:value={search} /></label>
        {#each filterOptions as filter (filter.key)}
          <label>{t(filter.key)}
            <select bind:value={filters[filter.key]}>
              <option value="">{t('all')}</option>
              {#each filter.options as option (option.value)}
                <option value={option.value}>{option.label}</option>
              {/each}
            </select>
          </label>
        {/each}
        <label>{t('spoolAction')}
          <select bind:value={assignmentFilter} disabled={positionsError}>
            <option value="">{t('all')}</option>
            <option value="assigned">{t('assigned')}</option>
            <option value="unassigned">{t('notAssigned')}</option>
          </select>
        </label>
        {#if search || assignmentFilter || Object.values(filters).some(Boolean)}
          <button type="button" onclick={() => { search = ''; assignmentFilter = ''; filters = {material:'', color:'', vendor:'', location:''}; }}>{t('resetFilters')}</button>
        {/if}
      </div>
      {#if filtered.length}
        <div class="table-scroll">
          <table>
            <thead><tr>
              {#each ['id', 'name', 'material', 'vendor', 'weight', 'location'] as key}
                <th scope="col" aria-sort={order === key ? (descending ? 'descending' : 'ascending') : undefined}>
                  <button type="button" class="column-sort" onclick={() => changeSort(key)}>{t(key)}{order === key ? (descending ? ' ↓' : ' ↑') : ''}</button>
                </th>
              {/each}
              <th scope="col">{t('mountedAt')}</th>
              <th scope="col" class="assignment-cell">{t('spoolAction')}</th>
            </tr></thead>
            <tbody>
              {#each filtered as spool (spool.id)}
                <tr>
                  <td>#{spool.id}</td>
                  <td class="filament-cell"><button type="button" class="filament-link" onclick={() => showDetails(spool)}><span class="swatch" style:background={color(spool)}></span>{spool.filament.name}<span class="link-glyph" aria-hidden="true">↗</span></button></td>
                  <td>{spool.filament.material || '—'}</td>
                  <td>{spool.filament.vendor?.name || '—'}</td>
                  <td>{weight(spool.remaining_weight)}</td>
                  <td>{spool.location || '—'}</td>
                  <td class:muted={!placements.has(spool.id)} title={placementLabel(spool)}>{placementLabel(spool)}</td>
                  <td class="assignment-cell"><button type="button" disabled={!target || target.spool_id === spool.id || saving || positionsError || connection !== 'ready'}
                    aria-label={`${t('assign')} ${spool.filament.name} #${spool.id}`}
                    onclick={() => target && save(target, spool.id)}>{t(target?.spool_id === spool.id ? 'assigned' : 'assign')}</button></td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {:else}
        <p class="muted">{t(spools.length ? 'noResults' : 'emptyInventory')}</p>
      {/if}
  {/if}
  <dialog bind:this={bookingDialog} aria-label={t(bookingRow?.pending_mm > 0 ? 'pendingTitle' : 'openUsage')} onpointerdown={dismissOnBackdrop}>
    <div class="dialog-heading">
      <div><h2>{t(bookingRow?.pending_mm > 0 ? 'pendingTitle' : 'openUsage')}</h2>
        {#if bookingRow}<p class="muted">{bookingRow.name || bookingRow.device} · {toolLabel(bookingRow.tool)}</p>{/if}
      </div>
      {#if !(bookingRow?.pending_mm > 0)}
        <form method="dialog"><button type="submit">{t('close')}</button></form>
      {/if}
    </div>
    {#if writeError}<p role="alert">{writeError}</p>{/if}
    {#if bookingRow?.pending_mm > 0}
      <dl class="pending-details">
        <div><dt>{t('spool')}</dt><dd>#{pendingSpoolID}{pendingSpoolName ? ` · ${pendingSpoolName}` : ''}</dd></div>
        <div><dt>{t('pendingLength')}</dt><dd>{usageLength.format(bookingRow.pending_mm)} mm</dd></div>
        <div><dt>{t('pendingReason')}</dt><dd>{t(pendingReasons[bookingRow.pending_reason] ?? 'pendingUnconfirmed')}</dd></div>
      </dl>
      <p class="pending-help">{t('reconcileHelp')}</p>
      <div class="pending-actions">
        <form method="dialog"><button type="submit">{t('cancel')}</button></form>
        <button class="primary" type="button" disabled={saving || loading || positionsError} onclick={() => save(bookingRow, 0, true)}>{t('confirm')}</button>
      </div>
    {:else if !openUsage.length}
      <p role="status">{t('noOpenUsage')}</p>
    {:else}
      <ul class="usage-list">
        {#each openUsage as [print, usage] (print)}
          {@const bookingKey = JSON.stringify([bookingTool, print])}
          <li>
            <div class="usage-row">
              <div class="usage-file">
                <strong>{print ? usage.name || t('unnamedPrint') : t('unbookedUsage')}</strong>
                {#if /^\d{19}$/.test(print)}<small class="muted">{printDate.format(Number(print) / 1e6)}</small>{/if}
              </div>
              <span class="usage-length">{usage.mm.toFixed(2)} mm</span>
              <button type="button" aria-expanded={confirming === bookingKey} disabled={saving || connection !== 'ready'}
                onclick={() => { bookingSpool = 0; confirming = confirming === bookingKey ? '' : bookingKey; }}>{t('chooseSpool')}</button>
            </div>
            {#if confirming === bookingKey}
              <div class="usage-form">
                <label>{t('bookingSpool')}
                  <select bind:value={bookingSpool}>
                    <option value={0}>{t('chooseSpool')}</option>
                    {#each spools as spool (spool.id)}
                      <option value={spool.id}>#{spool.id} · {spool.filament.name}{spool.filament.material ? ' · ' + spool.filament.material : ''}</option>
                    {/each}
                  </select>
                </label>
                <button type="button" disabled={saving || !bookingSpool || connection !== 'ready'}
                  onclick={() => save(bookingRow, bookingSpool, false, true, print)}>{t('bookUsage')}</button>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </dialog>
  <dialog bind:this={details} aria-label={t('filamentDetails')} onpointerdown={dismissOnBackdrop}>
    <div class="dialog-heading">
      <div><p class="muted">{t('filamentDetails')}</p><h2>{detail?.filament.name || t('filamentDetails')}</h2></div>
      <form method="dialog"><button type="submit">{t('close')}</button></form>
    </div>
    {#if detail}
      <div class="fact-panel">
        {@render spoolArt(color(detail))}
        <dl>
          {#each facts(detail.filament) as [key, value]}
            <div><dt>{t(key)}</dt><dd>{value}</dd></div>
          {/each}
        </dl>
      </div>
      {#if canEdit}
        <form class="edit-spool" onsubmit={(event) => { event.preventDefault(); void editInventory(); }}>
          <h3>{t('editInventory')} · #{detail.id}</h3>
          <label>{t('location')}<input maxlength="256" bind:value={editLocation} /></label>
          <label>{t('weight')} (g)<input type="number" min="0" max={detail.initial_weight} step="any"
            disabled={detail.initial_weight == null} bind:value={editWeight} /></label>
          {#if editError}<p role="alert">{editError}</p>{/if}
          <div class="actions">
            <button type="submit" disabled={editingSpool || (editLocation === originalLocation && (editWeight === undefined || editWeight === originalWeight))}>{t('saveInventory')}</button>
            <button type="button" disabled={editingSpool || positionsError || placements.has(detail.id)}
              title={placements.has(detail.id) ? t('archiveInUse') : undefined} onclick={() => editInventory(true)}>{t('archiveSpool')}</button>
          </div>
          {#if placements.has(detail.id)}<p class="muted">{t('archiveInUse')}</p>{/if}
        </form>
      {/if}
      <h3>{t('reels')}</h3>
      <ul class="related">
        {#each related as spool (spool.id)}
          <li>
            <strong>#{spool.id}</strong><span>{weight(spool.remaining_weight)}</span><span>{spool.location || '—'}</span>
            <span class="muted">{placementLabel(spool)}</span>
            {#if spool.initial > 0 && spool.remaining_weight != null}
              <progress max={spool.initial} value={Math.min(spool.initial, Math.max(0, spool.remaining_weight))} aria-label={t('weight')}></progress>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </dialog>
  <footer>{t('attribution')}</footer>
</section>

{#snippet spoolArt(filament)}
  <span class="spool-art" style:--material-colour={filament} aria-hidden="true">
    <span class="spool-light">{@html spoolPos}</span>
    <span class="spool-dark">{@html spoolNeg}</span>
  </span>
{/snippet}

<style>
  .workspace { box-sizing: border-box; width: 100%; min-width: 0; padding: clamp(.75rem, 1.5vw, 1.75rem); color: var(--foreground, inherit); }
  header, .inventory-header, .tool-head, .actions { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: .6rem 1rem; }
  header { margin-bottom: 1.3rem; }
  h1 { font-size: 1.6rem; font-weight: 650; margin: 0; }
  h2 { font-size: 1.05rem; font-weight: 650; margin: 0 0 .45rem; }
  h3 { font-size: .95rem; margin: 0; font-weight: 650; }
  h4 { font-size: .9rem; margin: 0; font-weight: 600; }
  .notice, article, .table-scroll { background: var(--surface, transparent); border: 1px solid var(--border, #777); border-radius: .55rem; }
  .notice { max-width: 42rem; padding: 1.35rem; border-inline-start: .24rem solid var(--primary, #e85d28); }
  .notice p { margin: 0 0 1rem; }
  .initial-load { max-width: none; }
  progress { display: block; width: 100%; margin-top: .75rem; accent-color: var(--primary, #ff6b35); }
  .actions { justify-content: flex-start; }
  .cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 16rem), 1fr)); gap: .8rem; align-items: start; }
  .cards.compact { grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr)); gap: .55rem; }
  .cards.compact article { gap: .4rem; padding: .65rem; }
  .cards.compact .spool-face { grid-template-rows: 3.45rem repeat(3, minmax(1.4rem, auto)); gap: .1rem; }
  .cards.compact .spool-art { height: 3.45rem; width: 4.75rem; }
  .cards.compact .card-actions button { font-size: .85rem; padding: .3rem .5rem; }
  .printers { display: grid; gap: .95rem; }
  .printer { display: grid; grid-template-columns: minmax(7rem, 11rem) minmax(0, 1fr); gap: .9rem; min-width: 0; border: 1px solid var(--border, #777); border-radius: .65rem; padding: .8rem; scroll-snap-align: start; }
  .printer-heading, .quick-status { display: flex; align-items: center; gap: .75rem; flex-wrap: wrap; }
  .printer-heading { flex-direction: column; justify-content: center; align-items: center; align-self: center; text-align: center; padding: .55rem; }
  .printer-heading button { width: 100%; }
  .printer-heading img { object-fit: contain; width: min(100%, 7.5rem); height: 7.5rem; }
  .quick-status button { margin-inline-start: auto; }
  @media (max-width: 640px) {
    .printer { grid-template-columns: minmax(0, 1fr); }
    .printer-heading { flex-direction: row; text-align: start; }
    .printer-heading img { width: 3rem; height: 3rem; }
  }
  article { min-width: 0; padding: .9rem; display: flex; flex-direction: column; gap: .65rem; }
  .muted, footer { color: var(--muted-foreground, inherit); }
  .spool-face { display: grid; justify-items: center; text-align: center; grid-template-rows: 5rem repeat(3, minmax(1.4rem, auto)); gap: .18rem; min-width: 0; }
  .spool-weight { line-height: 1.4; white-space: nowrap; }
  .spool-face > :is(strong, .muted) { max-width: 100%; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .tracking { font-size: .8rem; padding: .35rem .55rem; border-radius: .25rem; background: var(--muted, transparent); margin: auto 0 0; }
  .available { border-inline-start: .2rem solid #368463; }
  label { display: grid; gap: .3rem; font-size: .85rem; }
  button, select, input, .action { font: inherit; color: var(--foreground, inherit); background: var(--background, transparent); border: 1px solid var(--border, #777); border-radius: .3rem; padding: .45rem .65rem; }
  button, .action { cursor: pointer; display: inline-block; text-decoration: none; font-weight: 600; }
  button:disabled, select:disabled { opacity: .65; cursor: default; }
  :is(button, select, input, a):focus-visible { outline: 2px solid var(--ring, #e85d28); outline-offset: 2px; }
  .primary { color: var(--primary-foreground, #151515); background: var(--primary, #ff6b35); }
  select { width: 100%; min-width: 0; }
  .inventory-header { margin: 1.65rem 0 .7rem; }
  .filters { display: flex; flex-wrap: wrap; gap: .6rem; align-items: end; margin-bottom: .8rem; }
  .filters label { min-width: 7.5rem; max-width: 100%; }
  .filters input { width: min(100%, 17rem); }
  .filters :is(input, select, button) { box-sizing: border-box; height: 2.65rem; line-height: 1.2; font-size: .875rem; }
  .column-sort { padding: 0; border: 0; background: transparent; white-space: nowrap; }
  .card-actions { position: relative; display: grid; gap: .4rem; }
  .card-actions button { width: 100%; }
  .release-button:disabled { opacity: .5; }
  .target-tool { border-color: #ef7c45; box-shadow: inset 0 0 0 1px #ef7c45; }
  .printer-tools { min-width: 0; }
  [aria-expanded="true"] { border-color: var(--ring, #e85d28); }
  .picker, .fact-panel { padding: .8rem; background: var(--muted, transparent); border-radius: .4rem; }
  .dialog-heading, .fact-panel { display: flex; align-items: center; gap: 1rem; }
  .picker {
    position: absolute; z-index: 5; inset: calc(100% + .25rem) 0 auto;
    background: var(--surface, Canvas); border: 1px solid var(--border, #777);
    box-shadow: 0 .6rem 1.5rem #0004;
  }
  .picker input { width: 100%; box-sizing: border-box; }
  .options, .related { list-style: none; padding: 0; margin: .65rem 0 0; }
  .options { max-height: 15rem; overflow: auto; }
  .options li + li { margin-top: .25rem; }
  .options button { display: flex; width: 100%; align-items: center; justify-content: space-between; gap: .5rem; text-align: start; }
  .assignment-cell button { white-space: nowrap; }
  .assignment-cell { text-align: center; }
  .assignment-cell button { width: min(100%, 8rem); }
  td.filament-cell { padding: 0; }
  .filament-link { display: block; box-sizing: border-box; width: 100%; padding: .65rem .8rem; border: 0; background: transparent; text-align: start; }
  .filament-link:hover { background: var(--muted, transparent); }
  .link-glyph { margin-inline-start: .5rem; color: var(--muted-foreground, inherit); }
  dialog { position: fixed; inset: 0; margin: auto; box-sizing: border-box; color: var(--foreground, CanvasText); background: var(--surface, Canvas); border: 1px solid var(--border, #777); border-radius: .8rem; width: min(48rem, calc(100% - 2rem)); height: fit-content; max-height: calc(100dvh - 2rem); overflow: auto; padding: clamp(1rem, 3vw, 1.6rem); box-shadow: 0 1.2rem 4rem #0005; }
  dialog::backdrop { background: #0008; }
  .dialog-heading { justify-content: space-between; margin-bottom: .85rem; }
  .edit-spool { display: grid; gap: .65rem; margin-block: 1rem; }
  .edit-spool label { display: grid; gap: .25rem; }
  .open-usage-button { margin-block-end: .4rem; }
  .pending-banner { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: .55rem;
    background: color-mix(in srgb, #d98f32 12%, transparent); border-inline-start: .2rem solid #bb7a25;
    padding: .5rem .65rem; border-radius: .35rem; }
  .pending-banner span { display: block; font-size: .82rem; }
  .pending-details { grid-template-columns: 1fr; gap: .6rem;
    padding: .75rem; border: 1px solid var(--border, #777); border-radius: .45rem; }
  .pending-details div { display: grid; grid-template-columns: min(60%, 11rem) minmax(0, 1fr);
    align-items: baseline; gap: .75rem; overflow-wrap: anywhere; }
  .pending-help { margin: 1rem 0 1.25rem; max-width: 62ch;
    color: var(--muted-foreground, inherit); line-height: 1.5; }
  .pending-actions { display: flex; gap: .5rem; justify-content: flex-end; flex-wrap: wrap; }
  .usage-list { list-style: none; margin: 0; padding: 0; }
  .usage-list li { border-block-start: 1px solid var(--border, #777); padding: .75rem 0; }
  .usage-row { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: .75rem; }
  .usage-file { min-width: 0; display: grid; gap: .2rem; overflow-wrap: anywhere; }
  .usage-length { white-space: nowrap; font-variant-numeric: tabular-nums; }
  .usage-form { display: flex; flex-wrap: wrap; align-items: end; gap: .75rem; margin-top: .65rem; }
  .usage-form label { display: grid; gap: .25rem; flex: 1; min-width: min(100%, 12rem); }
  .usage-form select { min-width: 0; width: 100%; }
  @media (max-width: 520px) { .usage-row { grid-template-columns: minmax(0, 1fr) auto; } .usage-row button { justify-self: start; } }
  .dialog-heading p { margin: 0; }
  .dialog-heading h2 { font-size: 1.45rem; margin: .2rem 0 0; }
  .fact-panel { margin-bottom: 1rem; }
  .spool-art { display: block; width: 6.7rem; height: 5rem; flex: 0 0 6.7rem; }
  .spool-art > span { height: 100%; }
  .spool-light, :global(.dark) .spool-dark { display: block; }
  .spool-dark, :global(.dark) .spool-light { display: none; }
  dl { display: grid; flex: 1; grid-template-columns: repeat(auto-fit, minmax(min(100%, 8rem), 1fr)); gap: .75rem 1rem; margin: 0; }
  dt { color: var(--muted-foreground, inherit); font-size: .8rem; }
  dd { margin: 0; font-weight: 600; }
  .related li { display: grid; grid-template-columns: auto auto 1fr; align-items: center; gap: .35rem .7rem; padding: .55rem 0; border-bottom: 1px solid var(--border, #777); }
  .related li .muted, .related progress { grid-column: 1 / -1; margin: 0; }
  .table-scroll { overflow-x: auto; }
  table { width: 100%; min-width: 74rem; table-layout: fixed; border-collapse: collapse; text-align: left; }
  th:nth-child(1) { width: 8%; }
  th:nth-child(2) { width: 20%; }
  th:nth-child(3) { width: 9%; }
  th:nth-child(4) { width: 14%; }
  th:nth-child(5) { width: 10%; }
  th:nth-child(6) { width: 10%; }
  th:nth-child(7) { width: 18%; }
  th:nth-child(8) { width: 11%; }
  th, td { box-sizing: border-box; }
  th, td, .filament-link { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  th, td { padding: .65rem .8rem; border-bottom: 1px solid var(--border, #777); }
  th { font-size: .82rem; background: var(--muted, transparent); }
  tr:last-child td { border-bottom: 0; }
  .swatch { display: inline-block; width: .85rem; height: .85rem; border-radius: .2rem; vertical-align: -.05em; margin-inline-end: .3rem; border: 1px solid var(--border, #777); }
  footer { font-size: .8rem; margin-top: 1.25rem; }
</style>

