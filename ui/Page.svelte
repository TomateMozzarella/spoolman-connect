<script>
  import TabStrip from './tab-strip.js';
  import { bookedUsageGroups } from './booking-groups.js';
  import IconButton from './icon-button.js';
  import SpoolSearch from './spool-search.js';
  import SpoolIcon from './spool-icon.js';
  import ActionInfo from './action-info.js';
  import SelectMenu from './select-menu.js';
  import { spoolPos, spoolNeg } from './spool-art.js';
  import { filamentMass, remainingFraction, spoolIdentity, groupPickerSpools, matchesSpool, colourGroup, hexColour, toolLabel as formatToolLabel } from './filament.js';
  import { onMount, tick } from 'svelte';
  import UsageStatistics from './usage-statistics.js';
  import Preferences from './preferences.js';
  import SpoolOption from './spool-option.js';
  import ConfirmAction from './confirm-action.js';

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
  let confirmation = $state();
  let verifiedBookingVersion = $state();
  let search = $state('');
  let pickerKey = $state('');
  let quickDevice = $state('');
  let pickerSearch = $state('');
  let pickerInput = $state();
  let pickerDialog = $state();
  let selectedCandidate = $state(0);
  let pickerColor = $state('');
  let pickerVendor = $state('');
  const pickerRow = $derived(rows.find((row) => keyOf(row) === pickerKey));
  const currentSpool = $derived(spools.find((spool) => spool.id === pickerRow?.spool_id));
  let details = $state();
  let detailId = $state(0);
  let detailTab = $state('filamentDetails');
  let detailBody = $state();
  let bookingGroupDialog = $state();
  let bookingGroup = $state([]);
  function selectDetailTab(id) {
    detailTab = id;
    if (detailBody) detailBody.scrollTop = 0;
  }
  async function showBookingGroup(entries) {
    bookingGroup = entries;
    await tick();
    if (!bookingGroupDialog.open) bookingGroupDialog.showModal();
  }
  let detailHistoryPage = $state(1);
  const detailHistorySize = 12;
  let canEdit = $state(false);
  let editLocation = $state('');
  let editWeight = $state();
  let weightDialog = $state();
  let editComment = $state('');
  let originalComment = $state('');
  let spoolmanURL = $state('');
  let favoritesOnly = $state(false);
  let pickerFavorites = $state(false);
  let pickerMaterial = $state('');
  let syncOpen = $state(false);
  const favorites = $derived(inventory.readFavorites());
  const pickerLayout = $derived(inventory.readPickerLayout());
  const printWarningKey = 'hide-print-warning';
  const printWarnings = $derived(inventory.personal.get(printWarningKey) !== "true");
  const syncStatus = $derived(loading && connection !== 'ready' ? 'syncWaiting' :
    connection === 'ready' && !positionsError ? 'syncCurrent' :
    connection === 'unconfigured' || connection === 'invalid' ? 'syncSetup' : 'syncUnavailable');
  let originalLocation = $state('');
  let originalWeight = $state();
  let editingSpool = $state(false);
  let editError = $state('');
  let selection = $state('');
  let printerChoice = $state('');
  let filters = $state({material:'', color:'', vendor:'', location:''});
  let filterDialog = $state();
  let draftFilters = $state({material:'', color:'', vendor:'', location:''});
  let draftAssignment = $state('');
  let draftFavorites = $state(false);
  let filterCount = $derived(Object.values(filters).filter(Boolean).length + Number(!!assignmentFilter) + Number(favoritesOnly));
  let assignmentFilter = $state('');
  let order = $state('id');
  let descending = $state(false);
  const views = ['overview', 'history', 'statistics'];
  const requestedView = new URLSearchParams(window.location.search).get('tab');
  let view = $state(views.includes(requestedView) ? requestedView : 'overview');
  let tabContent = $state();
  let sawInitialLoad = false;
  $effect(() => {
    if (loading && !connection) {
      sawInitialLoad = true;
    } else if (sawInitialLoad && tabContent) {
      sawInitialLoad = false;
      if (!matchMedia('(prefers-reduced-motion: reduce)').matches) {
        tabContent.animate([{opacity:.55},{opacity:1}], {duration:180,easing:'ease-out'});
      }
    }
  });
  async function selectView(item) {
    if (item === view) return;
    const direction = views.indexOf(item) > views.indexOf(view) ? 1 : -1;
    view = item;
    await tick();
    if (!matchMedia('(prefers-reduced-motion: reduce)').matches) {
      tabContent?.getAnimations().forEach(animation => animation.cancel());
      tabContent?.animate([{opacity:0.6, transform:`translateX(${direction * 20}px)`},{opacity:1,transform:'none'}],
        {duration:180,easing:'ease-out'});
    }
  }
  let settingsDialog = $state();
  let helpDialog = $state();
  let settingsBusy = $state(false);
  let settingsOpen = $state(false);
  let refreshing = $state(false);
  const pageSizes = [10, 25, 50, 100, 0];
  const spoolPageSize = $derived(savedPageSize('inventory'));
  const historyPageSize = $derived(savedPageSize('history'));
  let spoolPage = $state(1);
  let historySearch = $state('');
  const historyFilters = ['all', 'needsReview', 'toBook', 'recentBookings'];
  let historyFilter = $state('all');
  let historySort = $state('date');
  let historyDescending = $state(true);
  let historyPage = $state(1);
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
  const detailHistory = $derived(detail && detailTab === 'spoolHistory' ? bookedGroups.flatMap((entries) => {
    if (entries[0].job) return entries.filter((entry) => entry.spool_id === detail.id).map((entry) => [entry]);
    return entries[0].spool_id === detail.id ? [entries] : [];
  }).sort((a, b) => historyDate(b) - historyDate(a)) : []);
  const detailHistoryPages = $derived(pageCount(detailHistory.length, detailHistorySize));
  const currentDetailHistoryPage = $derived(Math.min(detailHistoryPage, detailHistoryPages));
  let related = $derived(detail ? spools.filter((spool) => detail.filament.id ? spool.filament.id === detail.filament.id : spool.id === detailId) : []);
  let pickerResults = $derived(spools.filter((spool) => (!quickDevice || !placements.has(spool.id)) &&
      (!pickerLayout.favorites || !pickerFavorites || favorites.includes(spool.id)) &&
      (!pickerMaterial || spool.filament.material === pickerMaterial) &&
      (!pickerColor || colorGroup(spool) === pickerColor) &&
      (!pickerVendor || spool.filament.vendor?.name === pickerVendor) &&
      matchesSpool(spool, pickerSearch, t('color_' + colorGroup(spool))))
    .sort((a,b) => Number(placements.has(a.id)) - Number(placements.has(b.id)) ||
      collator.compare(a.filament.name, b.filament.name) || a.id - b.id));
  const candidate = $derived(pickerResults.find((spool) => spool.id === selectedCandidate));
  const pickerGroups = $derived(groupPickerSpools(pickerResults, favorites, pickerLayout));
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
  const bookingDate = new Intl.DateTimeFormat(undefined, {dateStyle:'short', timeStyle:'medium'});
  const usageLength = new Intl.NumberFormat(undefined, {maximumFractionDigits:2});
  const usageMass = new Intl.NumberFormat(undefined, {maximumFractionDigits:2, minimumFractionDigits:2});
  const spoolsById = $derived(new Map(spools.map((spool) => [spool.id, spool])));
  let reviewRows = $derived(visible.filter((row) => row.pending_mm > 0));
  let unbookedPrints = $derived(usageGroups(visible.flatMap((row) => usageEntries(row)
    .map(([print, entry]) => ({...entry, print, row})))));
  const bookedGroups = $derived(bookedUsageGroups(rows.flatMap((row) => (row.history ?? [])
    .map((entry) => ({...entry, row})))
    .sort((a, b) => (Date.parse(b.at) || 0) - (Date.parse(a.at) || 0))));
  const recentPrints = $derived(deviceId ? bookedGroups.filter((entries) => entries[0].row.device === deviceId) : bookedGroups);
  let historyRows = $derived([
    ...reviewRows.map((row) => ({status:'needsReview', entries:[{row, name:row.pending_print?.name, mm:row.pending_mm,
      spool_id:row.pending_spool_id || row.spool_id}]})),
    ...unbookedPrints.map((entries) => ({status:'toBook', entries})),
    ...recentPrints.map((entries) => ({status:'recentBookings', entries})),
  ].filter((row) => (historyFilter === 'all' || historyFilter === row.status) &&
    (!historySearch.trim() || row.entries.some((entry) => entry.name?.toLocaleLowerCase().includes(historySearch.trim().toLocaleLowerCase()))))
    .sort(compareHistory));
  let historyPageCount = $derived(pageCount(historyRows.length, historyPageSize));
  let currentHistoryPage = $derived(Math.min(historyPage, historyPageCount));
  const pendingReasons = {
    offline: 'pendingOffline',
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
    (!favoritesOnly || favorites.includes(spool.id)) &&
    (!assignmentFilter || placements.has(spool.id) === (assignmentFilter === 'assigned')) &&
    Object.keys(field).every((key) => !filters[key] || filters[key] === field[key](spool))
  ).sort((a, b) => {
    if (order === 'lastUsed') {
      const first = Date.parse(a.last_used);
      const second = Date.parse(b.last_used);
      if (!Number.isFinite(first) || !Number.isFinite(second)) {
        return Number(!Number.isFinite(first)) - Number(!Number.isFinite(second)) || a.id - b.id;
      }
      return (descending ? second - first : first - second) || a.id - b.id;
    }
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
  let spoolPageCount = $derived(pageCount(filtered.length, spoolPageSize));
  let currentSpoolPage = $derived(Math.min(spoolPage, spoolPageCount));

  function savedPageSize(table) {
    try {
      const saved = inventory.personal.get('page-size-' + table);
      if (saved != null && pageSizes.includes(Number(saved))) return Number(saved);
    } catch {}
    return 50;
  }

  function changePageSize(table, size) {
    try { inventory.personal.set('page-size-' + table, String(size)); } catch {}
    if (table === 'history') {
      historyPage = 1;
    } else {
      spoolPage = 1;
    }
  }

  function pageCount(length, size) { return size ? Math.max(1, Math.ceil(length / size)) : 1; }
  function pageRows(items, page, size) { return size ? items.slice((page - 1) * size, page * size) : items; }
  function pageNumbers(current, count) {
    return [...new Set([1, current - 1, current, current + 1, count])]
      .filter((page) => page >= 1 && page <= count).sort((a,b) => a-b);
  }

  async function refreshDashboard() {
    if (refreshing) return;
    refreshing = true;
    try { await inventory.refreshDashboard(); }
    finally { refreshing = false; }
  }

  function openSettings() {
    if (!settingsDialog.open) {
      settingsOpen = true;
      settingsDialog.showModal();
    }
  }

  function keyOf(row) { return JSON.stringify([row.device, row.tool]); }

  function usageEntries(row) {
    return [...Object.entries(row.open_prints ?? {}).sort(([a], [b]) => b.localeCompare(a)),
      ...(row.unassigned_mm > 0 ? [['', { mm: row.unassigned_mm }]] : [])];
  }

  function usageGroups(entries) {
    return [...Map.groupBy(entries, (entry) => JSON.stringify([entry.row.device,
      entry.job || [entry.row.tool, entry.print || entry.at || '']])).values()];
  }

  function lastUsed(spool) {
    const time = Date.parse(spool.last_used);
    return Number.isFinite(time) ? printDate.format(time) : t('noLastUsed');
  }

  function usageAmount(mm, spoolID, storedGrams) {
    if (data.usageUnit !== 'mm') {
      const grams = mass(mm, spoolID, storedGrams);
      if (Number.isFinite(grams) && grams > 0) return `${grams < 0.01 ? '< 0.01' : usageMass.format(grams)} g`;
    }
    return `${usageLength.format(mm)} mm`;
  }

  function mass(mm, spoolID, storedGrams) {
    return storedGrams || filamentMass(mm, spoolsById.get(spoolID)?.filament);
  }

  function historyDate(entries) {
    const entry = entries[0];
    return Date.parse(entry.at) || Number(entry.print || 0) / 1e6;
  }

  function groupConsumption(entries) {
    if (data.usageUnit === 'mm') return entries.reduce((sum, item) => sum + item.mm, 0);
    const weights = entries.map((item) => mass(item.mm, item.spool_id, item.grams));
    return weights.every((grams) => grams > 0) ? weights.reduce((sum, grams) => sum + grams, 0) : 0;
  }

  function groupedUsageAmount(entries) {
    return usageAmount(entries.reduce((sum, item) => sum + item.mm, 0), 0, groupConsumption(entries));
  }

  function compareHistory(left, right) {
    const measure = historySort === 'date' ? historyDate : groupConsumption;
    const a = measure(left.entries), b = measure(right.entries);
    if (!a || !b) return Number(!a) - Number(!b);
    return historyDescending ? b - a : a - b;
  }

  function sortHistory(key) {
    historyDescending = historySort === key ? !historyDescending : true;
    historySort = key;
    historyPage = 1;
  }

  async function showBookings(row, print) {
    bookingTool = keyOf(row);
    verifiedBookingVersion = undefined;
    confirming = print === undefined || row.pending_mm > 0 ? '' : JSON.stringify([bookingTool, print]);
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
    descending = order === key ? !descending : key === 'lastUsed';
    order = key;
    spoolPage = 1;
  }

  function setPrintWarnings(enabled) {
    inventory.personal.set(printWarningKey,String(!enabled));
  }

  function openFilters() {
    draftFilters = {...filters};
    draftAssignment = assignmentFilter;
    draftFavorites = favoritesOnly;
    filterDialog.showModal();
  }

  function applyFilters(event) {
    event.preventDefault();
    filters = {...draftFilters};
    assignmentFilter = draftAssignment;
    favoritesOnly = draftFavorites;
    spoolPage = 1;
    filterDialog.close();
  }

  async function chooseFor(row, quick = false, scroll = false) {
    quickDevice = quick ? row.device : '';
    selection = keyOf(row);
    pickerKey = selection;
    pickerMaterial = '';
    pickerFavorites = false;
    pickerSearch = '';
    pickerColor = '';
    pickerVendor = '';
    selectedCandidate = 0;
    await tick();
    if (!pickerDialog.open) pickerDialog.showModal();
    if (scroll) pickerInput?.scrollIntoView?.({ block: 'nearest' });
    pickerInput?.focus();
  }

  async function showDetails(spool) {
    detailId = spool.id;
    detailTab = 'filamentDetails';
    detailHistoryPage = 1;
    canEdit = false;
    editError = '';
    editLocation = originalLocation = spool.location || '';
    editWeight = undefined;
    editComment = originalComment = spool.comment || '';
    spoolmanURL = '';
    await tick();
    details.showModal();
    const policy = await inventory.call('inventory-policy').catch(() => null);
    if (detailId === spool.id && details.open) {
      canEdit = policy?.edit === true;
      spoolmanURL = policy?.spoolman_url || '';
    }
  }

  function adjustWeight() {
    if (!detail || editingSpool) return;
    editError = '';
    originalWeight = detail.remaining_weight == null ? undefined : Math.round(detail.remaining_weight * 100) / 100;
    editWeight = originalWeight;
    weightDialog.showModal();
  }

  async function editInventory(archive = false, weightOnly = false) {
    if (editingSpool || !canEdit || !detail || connection !== 'ready') return;
    const spoolId = detail.id;
    const changes = {};
    if (archive) {
      if (!await confirmation.ask(t('confirmArchive')) || editingSpool || detailId !== spoolId || !details.open || connection !== 'ready') return;
      changes.archived = true;
    } else if (weightOnly) {
      if (!Number.isFinite(editWeight) || editWeight === originalWeight) return;
      changes.remaining_weight = editWeight;
    } else {
      if (editComment !== originalComment) changes.comment = editComment;
      if (editLocation !== originalLocation) changes.location = editLocation;
      if (!Object.keys(changes).length) return;
    }
    editingSpool = true;
    editError = '';
    try {
      await inventory.editSpool(spoolId, changes);
      if (detailId !== spoolId) return;
      if (archive) details.close();
      else if (weightOnly) weightDialog.close();
      else {
        originalLocation = editLocation;
        originalComment = editComment;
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

  async function save(row, spool, resolve = false, book = false, print = '', retry = false) {
    if (saving) return;
    if (!resolve && !book && row.spool_id !== spool && row.printing) {
      if (row.switch_needs_pause) {
        writeError = t('pauseRequired');
        return;
      }
      if (printWarnings && !await confirmation.ask(
        t(row.spool_id && row.paused ? 'confirmSpoolChange' : 'printAssignmentWarning'),
        () => setPrintWarnings(false))) return;
    }
    saving = true;
    writeError = '';
    try {
      await inventory.save(row, spool, resolve, book, print, undefined, retry);
      if (resolve && bookingDialog?.open) bookingDialog.close();
      confirming = '';
      const next = !book && spool > 0 && quickDevice === row.device && pickerKey === keyOf(row) && nextFree(row.device, keyOf(row));
      if (next) await chooseFor(next, true);
      else {
        if (pickerDialog?.open) pickerDialog.close();
        pickerKey = '';
        quickDevice = '';
      }
    } catch (error) {
      if (retry) verifiedBookingVersion = undefined;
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
    if (saving || positionsError || assigned.length === 0 || !await confirmation.ask(`${name}\n\n${t('confirmReleaseAll')}`)) return;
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

  onMount(() => {
    if (requestedView === 'settings' && !deviceId) openSettings();
    const unsubscribe = inventory.subscribe((snapshot) => { data = snapshot; });
    void inventory.refreshVersion();
    const timer = setInterval(() => inventory.refreshVersion(), 5 * 60 * 1000);
    return () => { unsubscribe(); clearInterval(timer); };
  });
</script>

<ConfirmAction {host} bind:this={confirmation} />
{#snippet pageSize(table, label, size)}
  <label class="page-size">{t(label)}
    <SelectMenu label={t(label)} value={size} onchange={(next) => changePageSize(table, next)}
      options={pageSizes.map((option) => ({value:option,label:String(option || t('showAllRows'))}))} />
  </label>
{/snippet}

{#snippet tablePreferences()}
  <fieldset class="table-preferences">
    <legend>{t('pagePreferences')}</legend>
    <p>{t('pagePreferencesHelp')}</p>
    <div>
      {@render pageSize('inventory', 'inventory', spoolPageSize)}
      {@render pageSize('history', 'view_history', historyPageSize)}
    </div>
  </fieldset>
  <fieldset class="table-preferences picker-preferences">
    <legend>{t('pickerPreferences')}</legend>
    <p>{t('pickerPreferencesHelp')}</p>
    <label class="picker-toggle"><input type="checkbox" role="switch" checked={pickerLayout.favorites}
      onchange={(event) => inventory.setPickerLayout({favorites:event.currentTarget.checked})} /> {t('pickerShowFavorites')}</label>
    <label class="picker-toggle"><input type="checkbox" role="switch" checked={pickerLayout.recent}
      onchange={(event) => inventory.setPickerLayout({recent:event.currentTarget.checked})} /> {t('pickerShowRecent')}</label>
    <label>{t('pickerFirst')}
      <SelectMenu label={t('pickerFirst')} value={pickerLayout.first} maxWidth="20rem"
        disabled={!pickerLayout.favorites || !pickerLayout.recent} onchange={(first) => inventory.setPickerLayout({first})}
        options={[{value:'favorites',label:t('favorites')},{value:'recent',label:t('lastUsed')}]} />
    </label>
  </fieldset>
{/snippet}

{#snippet tableDetailLink(label, activate, swatch)}
  <button type="button" class="filament-link" aria-haspopup="dialog" onclick={activate}>
    {#if swatch}<span class="swatch" style:background={swatch} aria-hidden="true"></span>{/if}
    {label}<span class="link-glyph" aria-hidden="true">↗</span>
  </button>
{/snippet}

{#snippet pagination(current, count, goTo)}
  {#if count > 1}
    {@const pages = pageNumbers(current, count)}
    <nav class="history-pages" aria-label={t('historyPages')}>
      <button type="button" aria-label={t('historyPrevious')} disabled={current === 1} onclick={() => goTo(current-1)}>‹</button>
      {#each pages as page, index (page)}
        {#if index && page - pages[index-1] > 1}<span>…</span>{/if}
        <button type="button" aria-current={page === current ? 'page' : undefined} onclick={() => goTo(page)}>{page}</button>
      {/each}
      <button type="button" aria-label={t('historyNext')} disabled={current === count} onclick={() => goTo(current+1)}>›</button>
    </nav>
  {/if}
{/snippet}

<section class="workspace" data-spoolman-dashboard>
  <header>
    <div class="page-title">
      <h1>Spoolman Connect</h1>
      {#if data.installedVersion}
        <span class="installed-version" title={t(data.updateStatus === 'up-to-date' ? 'versionCurrent' : data.updateStatus === 'unknown' ? 'versionCheckUnavailable' : 'versionInstalled')}>
          v{data.installedVersion}
        </span>
      {/if}
    </div>
    <div class="actions">
      {#if data.updateVersion}
        {#key data.updateVersion}
          <a class="version-update" href={'/settings/extensions/' + encodeURIComponent(host.namespace)}
            title={t(data.updateStatus === 'blocked' ? 'versionBlockedHelp' : 'versionUpdateHelp')}>
            {t(data.updateStatus === 'blocked' ? 'versionBlocked' : 'versionUpdate')} · {data.updateVersion}
          </a>
        {/key}
      {/if}
      <div class="sync-control">
        <button type="button" class="icon-button" aria-label={t('refresh')} onclick={refreshDashboard} disabled={saving || refreshing}>
          <svg class:spinning={loading || refreshing} width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M20 7v5h-5M4 17v-5h5M6.1 6.1A8 8 0 0 1 20 12M4 12a8 8 0 0 0 13.9 5.9"/></svg>
        </button>
        <button type="button" class="sync-dot" data-status={syncStatus}
          aria-label={t(syncStatus)} aria-expanded={syncOpen} onclick={() => syncOpen = !syncOpen}></button>
        <div class="sync-tooltip" class:sync-open={syncOpen} role="status">
          <strong>{t(syncStatus)}</strong>
          {#if positionsError}<small>{t('positionsError')}</small>{/if}
          {#if data.lastSync}<small>{t('lastSync')} · {printDate.format(data.lastSync)}</small>{/if}
        </div>
      </div>
      {#if !deviceId}<button type="button" class="settings-trigger" aria-label={t('view_settings')} title={t('view_settings')} onclick={openSettings}>⚙</button>{/if}
      <button type="button" class="help-trigger" aria-label={t('helpAbout')} title={t('helpAbout')} onclick={() => helpDialog.showModal()}>?</button>
    </div>
  </header>
  {#if !deviceId}
    <div class="views">
      <TabStrip label="Spoolman Connect" selected={view} onchange={selectView}
        items={views.filter((item) => item !== 'statistics' || !data.statisticsMode).map((id) => ({
          id, label:t('view_' + id), count:id === 'history' ? reviewRows.length + unbookedPrints.length : 0,
        }))} />
    </div>
  {/if}
  {#if inventory.personal.error}<p role="alert" class="inventory-error">{t('personalSettingsFailed')}</p>{/if}
  <div bind:this={tabContent} class="tab-content">
  {#if !deviceId && view === 'statistics'}
    <UsageStatistics {host} {inventory} />
  {:else if loading && !connection}
    <div class="initial-load" role="status">
      <span class="muted">{t('loading')}</span>
      <div class="dashboard-skeleton" aria-hidden="true"><div><i></i><i></i></div><div><i></i><i></i><i></i></div></div>
    </div>
  {:else if connection === 'unconfigured' || connection === 'invalid'}
    <div class="notice">
      <h2>{t(connection === 'invalid' ? 'invalidTitle' : 'setupTitle')}</h2>
      <p>{t('setupHelp')}</p>
      <a class="action primary" href={settingsHref()}>{t('openSettings')}</a>
    </div>
  {:else if connection === 'unavailable' && !spools.length && (view !== 'history' || deviceId)}
    <div class="notice" role="alert">
      <h2>{t('unavailable')}</h2>
      <p>{inventoryError}</p>
      <div class="actions">
        <button type="button" class="primary" onclick={() => inventory.refresh()}>{t('retry')}</button>
        <a class="action" href={settingsHref()}>{t('openSettings')}</a>
      </div>
    </div>
  {:else if connection === 'ready' || spools.length || view === 'history'}
    {#if deviceId || view === 'overview'}
    <div class="inventory-header">
      <h2>{t('assignments')}</h2>
      {#if printers.length > 1}
        <label>{t('printer')}
          <SelectMenu label={t('printer')} value={activeTools[0]?.device} onchange={selectPrinter} disabled={saving} fit
            options={printers.map(([printer]) => ({value:printer.device,label:printer.name || printer.device}))} />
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
            {#if printer.printing}
              <span class="print-state" role="status">{t(printer.paused ? 'printerPaused' : 'printerPrinting')}</span>
            {/if}
            {#if tools.filter((tool) => tool.tool).length > 1}
              <div class="printer-actions">
              <button type="button" disabled={!firstFree || saving || positionsError || connection !== 'ready'}
                onclick={() => firstFree && chooseFor(firstFree, true)}>{t('quickAssign')}</button>
              <button type="button" disabled={!releasable.length || saving || positionsError || connection !== 'ready'}
                onclick={() => releaseAll(printer.name || printer.device, releasable)}>{t('releaseAll')}</button>
              </div>
            {/if}
          </div>
          <div class="printer-tools">
          <div class="cards" class:compact={tools.length > 1}>
      {#each tools as row (keyOf(row))}
        {@const key = keyOf(row)}
        {@const selected = spools.find((spool) => spool.id === row.spool_id)}
        <article class:empty-tool={!selected} class:target-tool={target && keyOf(target) === key}>
          <div class="tool-head">
            <h4>{row.tool ? toolLabel(row.tool) : t('noTools')}</h4>
          </div>
          <div class="spool-face">
            <div class="spool-art-row">
              {@render spoolArt(selected ? color(selected) : 'var(--border, #888)')}
              {#if row.spool_id}
                <span class="spool-number" title={`${t('id')} #${row.spool_id}`}>#{row.spool_id}</span>
              {/if}
            </div>
            <strong>{selected?.filament.name || (row.spool_id ? '—' : t('unassigned'))}</strong>
            <span class="muted">{selected ? [selected.filament.vendor?.name, selected.filament.material].filter(Boolean).join(' · ') || '—' : '—'}</span>
            <div class="tool-weight">{@render fillLevel(selected)}</div>
            {#if row.tag_full_weight > 0}
              <small class="muted">{t(row.tag_nominal ? 'tagNominalWeight' : 'tagActualWeight')} · {weight(row.tag_full_weight)}</small>
            {/if}
          </div>
          {#if row.tool && row.pending_mm > 0}
            <div class="pending-banner">
              <div><strong>{t(row.pending_reason === 'offline' ? 'pendingWaiting' : 'pendingPaused')}</strong>
                <span>{usageAmount(row.pending_mm, row.pending_spool_id || row.spool_id)} · {row.pending_spool_id || row.spool_id}</span>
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
              <div class="tool-action-row">
                <button type="button" aria-expanded={pickerKey === key} onclick={() => chooseFor(row)} disabled={row.switch_needs_pause || saving || positionsError || connection !== 'ready'}>{t(row.spool_id ? 'changeSpool' : 'chooseSpool')}</button>
                <button class="release-button" type="button" onclick={() => save(row, 0)}
                  disabled={!row.spool_id || row.switch_needs_pause || saving || positionsError || connection !== 'ready'}>{t('unassign')}</button>
                {#if saving || positionsError || connection !== 'ready'}
                  <ActionInfo text={t(saving ? 'actionUnavailable' : 'syncUnavailable')} />
                {:else if row.switch_needs_pause}
                  <ActionInfo text={t('pauseRequired')} />
                {:else if !row.spool_id}
                  <ActionInfo text={t('unassigned')} />
                {/if}
              </div>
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
    {/if}
  {#if !deviceId && view === 'history' && !positionsError}
    <section class="usage-history">
      <div class="filters">
        <label>{t('historySearch')}
          <input type="search" placeholder={t('historySearch')} bind:value={historySearch} oninput={() => historyPage = 1} />
        </label>
        <label>{t('historyStatus')}
          <SelectMenu label={t('historyStatus')} bind:value={historyFilter} onchange={() => historyPage = 1} height="2.65rem"
            options={historyFilters.map((filter) => ({value:filter,label:t(filter === 'recentBookings' ? 'bookedFilter' : filter)}))} />
        </label>
      </div>
      {#if historyRows.length}
        <!-- svelte-ignore a11y_no_noninteractive_tabindex (Allow keyboard users to scroll the table.) -->
        <div class="table-scroll" tabindex="0">
          <table class="history-table">
            <thead><tr>
              <th aria-sort={historySort === 'date' ? (historyDescending ? 'descending' : 'ascending') : undefined}>
                <button class="column-sort" type="button" onclick={() => sortHistory('date')}>{t('historyPrintDate')}{historySort === 'date' ? (historyDescending ? ' ↓' : ' ↑') : ''}</button>
              </th>
              <th>{t('mountedAt')}</th><th>{t('spool')}</th>
              <th aria-sort={historySort === 'consumption' ? (historyDescending ? 'descending' : 'ascending') : undefined}>
                <button class="column-sort" type="button" onclick={() => sortHistory('consumption')}>{t('historyConsumption')}{historySort === 'consumption' ? (historyDescending ? ' ↓' : ' ↑') : ''}</button>
              </th>
              <th>{t('historyStatus')}</th>
            </tr></thead>
            <tbody>
              {#each pageRows(historyRows, currentHistoryPage, historyPageSize) as {status, entries}}
                {@const grouped = status === 'recentBookings' && !entries[0].job && entries.length > 1}
                {#each grouped ? entries.slice(0,1) : entries as entry, index}
                  {@const bookedSpool = spoolsById.get(entry.spool_id)}
                  <tr>
                    {#if index === 0}
                      <td class:history-group-title={grouped} rowspan={grouped ? 1 : entries.length}>
                        {#if grouped}
                          {@render tableDetailLink(t('usageOutsidePrint'), () => showBookingGroup(entries))}
                        {:else}
                          <strong>{entries.find((item) => item.name)?.name || t(entry.job || entry.print ? 'unnamedPrint' : entry.spool_id ? 'usageOutsidePrint' : 'unbookedUsage')}</strong>
                        {/if}
                        {#if historyDate(entries)}<small>{printDate.format(historyDate(entries))}</small>{/if}
                      </td>
                    {/if}
                    <td>{entry.row.name || entry.row.device}<small>{toolLabel(entry.row.tool)}</small></td>
                    <td>
                      {#if bookedSpool}
                        <button type="button" class="filament-link history-spool" onclick={() => showDetails(bookedSpool)}>
                          <span class="swatch" style:background={color(bookedSpool)}></span>
                          <span>{bookedSpool.filament.name || t('spool')} <small>{bookedSpool.id}</small></span>
                          <span class="link-glyph" aria-hidden="true">↗</span>
                        </button>
                      {:else}
                        {entry.spool_id ? String(entry.spool_id) : '—'}
                      {/if}
                    </td>
                    <td>{grouped ? groupedUsageAmount(entries) : usageAmount(entry.mm, entry.spool_id, entry.grams)}</td>
                    <td>
                      {#if status === 'recentBookings'}
                        {t('booking_' + entry.state)}
                        {#if entry.retried}<small>{t('bookingRetried')}</small>{/if}
                        {#if entry.reason}<small>{t(pendingReasons[entry.reason] ?? 'pendingUnconfirmed')}</small>{/if}
                      {:else}
                        <button type="button" onclick={() => showBookings(entry.row, entry.print)}>
                          {t(status === 'needsReview' ? (entry.row.pending_reason === 'offline' ? 'pendingWaiting' : 'reconcile') : 'chooseSpool')}
                        </button>
                      {/if}
                    </td>
                  </tr>
                {/each}
              {/each}
            </tbody>
          </table>
        </div>
        {@render pagination(currentHistoryPage, historyPageCount, (page) => historyPage = page)}
      {:else}
        <p class="muted">{t('noHistoryEntries')}</p>
      {/if}
    </section>
  {/if}
    {#if deviceId || view === 'overview'}
      <div class="inventory-header">
        <div><h2>{t('inventory')}</h2><span class="muted">{spools.length} {t('reels')}</span></div>
        {#if targets.length}
          <label class="target">{t('target')}
            <SelectMenu label={t('target')} value={target ? keyOf(target) : ''} placeholder={t('selectTarget')} fit
              onchange={selectTarget} disabled={saving}
              options={targets.map((row) => ({value:keyOf(row),label:(row.name || row.device) + ' · ' + toolLabel(row.tool)}))} />
          </label>
        {/if}
      </div>
      <div class="filters inventory-filters">
        <label>{t('search')}<div class="inventory-search"><input type="search" placeholder={t('search')} bind:value={search} oninput={() => spoolPage = 1} />
          <button type="button" class="favorite inventory-star" aria-label={t('favorites')} title={t('favorites')} aria-pressed={favoritesOnly}
            onclick={() => { favoritesOnly = !favoritesOnly; spoolPage = 1; }}>{@render favoriteIcon()}</button>
        </div></label>
        <button type="button" class="filter-trigger" aria-label={t('filterSpools') + (filterCount ? ' (' + filterCount + ')' : '')} onclick={openFilters}>
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M3 5h18l-7 8v5l-4 2v-7z" /></svg>
          {#if filterCount}<span>{filterCount}</span>{/if}
        </button>
        <div class="desktop-filters">
        {#each filterOptions as filter (filter.key)}
          <label>{t(filter.key)}
            <SelectMenu label={t(filter.key)} bind:value={filters[filter.key]} onchange={() => spoolPage = 1} height="2.65rem"
              options={[{value:'',label:t('all')}, ...filter.options]} />
          </label>
        {/each}
        <label>{t('spoolAction')}
          <SelectMenu label={t('spoolAction')} bind:value={assignmentFilter} onchange={() => spoolPage = 1} disabled={positionsError}
            height="2.65rem" options={[{value:'',label:t('all')},{value:'assigned',label:t('assigned')},{value:'unassigned',label:t('notAssigned')}]} />
        </label>
        {#if favoritesOnly || search || assignmentFilter || Object.values(filters).some(Boolean)}
          <button type="button" onclick={() => { search = ''; assignmentFilter = ''; favoritesOnly = false; filters = {material:'', color:'', vendor:'', location:''}; spoolPage = 1; }}>{t('resetFilters')}</button>
        {/if}
        </div>
      </div>
      {#if writeError}<p class="inventory-error" role="alert">{writeError}</p>{/if}
      {#if filtered.length}
        <div class="inventory-desktop">
          <table class="inventory-table">
            <thead><tr>
              <th scope="col" class="favorite-cell"><span aria-label={t('favorites')}>★</span></th>
              {#each ['id', 'name', 'material', 'vendor', 'weight', 'location', 'lastUsed'] as key}
                <th scope="col" aria-sort={order === key ? (descending ? 'descending' : 'ascending') : undefined}>
                  <button type="button" class="column-sort" onclick={() => changeSort(key)}>{t(key)}{order === key ? (descending ? ' ↓' : ' ↑') : ''}</button>
                </th>
              {/each}
              <th scope="col">{t('mountedAt')}</th>
              <th scope="col" class="assignment-cell">{t('spoolAction')}</th>
            </tr></thead>
            <tbody>
              {#each pageRows(filtered, currentSpoolPage, spoolPageSize) as spool (spool.id)}
                <tr>
                  <td class="favorite-cell">{@render favoriteButton(spool)}</td>
                  <td>{spool.id}</td>
                  <td class="filament-cell">{@render tableDetailLink(spool.filament.name, () => showDetails(spool), color(spool))}</td>
                  <td>{spool.filament.material || '—'}</td>
                  <td>{spool.filament.vendor?.name || '—'}</td>
                  <td>{@render fillLevel(spool)}</td>
                  <td>{spool.location || '—'}</td>
                  <td class:muted={!spool.last_used} title={lastUsed(spool)}>{lastUsed(spool)}</td>
                  <td class:muted={!placements.has(spool.id)} title={placementLabel(spool)}>{placementLabel(spool)}</td>
                  <td class="assignment-cell">{@render inventoryAssignment(spool)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
        <div class="inventory-mobile">
          <label>{t('sortBy')} <SelectMenu label={t('sortBy')} value={order + ':' + descending} onchange={(next) => {
            const [column, direction] = next.split(':');
            order = column; descending = direction === 'true'; spoolPage = 1;
          }} options={['id','name','material','vendor','weight','location','lastUsed'].flatMap((column) => [
            {value:column + ':false',label:t(column) + ' ↑'},
            {value:column + ':true',label:t(column) + ' ↓'},
          ])} /></label>
          {#each pageRows(filtered, currentSpoolPage, spoolPageSize) as spool (spool.id)}
            <article>
              <header><button type="button" class="filament-link" onclick={() => showDetails(spool)}><span class="swatch" style:background={color(spool)}></span>{spool.filament.name} · {spool.id}</button>{@render favoriteButton(spool)}</header>
              <span class="muted">{[spool.filament.material, spool.filament.vendor?.name].filter(Boolean).join(' · ') || '—'}</span>
              {@render fillLevel(spool)}
              <dl><div><dt>{t('location')}</dt><dd>{spool.location || '—'}</dd></div><div><dt>{t('lastUsed')}</dt><dd>{lastUsed(spool)}</dd></div></dl>
              <footer><span>{placementLabel(spool)}</span>{@render inventoryAssignment(spool)}</footer>
            </article>
          {/each}
        </div>
        {@render pagination(currentSpoolPage, spoolPageCount, (page) => spoolPage = page)}
      {:else}
        <p class="muted">{t(spools.length ? 'noResults' : 'emptyInventory')}</p>
      {/if}
    {/if}
  {/if}
  </div>
  <dialog class="filter-dialog" bind:this={filterDialog} aria-label={t('filterSpools')} onpointerdown={dismissOnBackdrop}>
    <div class="filter-dialog-head">
      <h2>{t('filterSpools')}</h2>
      <button type="button" class="favorite filter-favorite" aria-label={t('favorites')} title={t('favorites')}
        aria-pressed={draftFavorites} onclick={() => draftFavorites = !draftFavorites}>
        {@render favoriteIcon()}
      </button>
      <IconButton label={t('close')} icon="close" onclick={() => filterDialog.close()} />
    </div>
    <form onsubmit={applyFilters}>
      {#each filterOptions as filter (filter.key)}
        <label>{t(filter.key)}
          <SelectMenu label={t(filter.key)} bind:value={draftFilters[filter.key]}
            options={[{value:'',label:t('all')}, ...filter.options]} />
        </label>
      {/each}
      <label>{t('spoolAction')}
        <SelectMenu label={t('spoolAction')} bind:value={draftAssignment} disabled={positionsError}
          options={[{value:'',label:t('all')},{value:'assigned',label:t('assigned')},{value:'unassigned',label:t('notAssigned')}]} />
      </label>
      <button class="filter-reset" type="button" onclick={() => { draftFilters = {material:'', color:'', vendor:'', location:''}; draftAssignment = ''; draftFavorites = false; }}>{t('resetFilters')}</button>
      <div class="filter-actions">
        <button type="button" onclick={() => filterDialog.close()}>{t('cancel')}</button>
        <button class="primary" type="submit">{t('applyFilters')}</button>
      </div>
    </form>
  </dialog>
  <dialog class="settings-dialog" bind:this={settingsDialog} aria-label={t('view_settings')}
    onpointerdown={(event) => { if (!settingsBusy) dismissOnBackdrop(event); }}
    oncancel={(event) => { if (settingsBusy) event.preventDefault(); }}
    onclose={() => { if (!settingsDialog.open) settingsOpen = false; }}>
    <div class="dialog-heading">
      <h2>{t('view_settings')}</h2>
      <IconButton label={t('close')} icon="close" disabled={settingsBusy} onclick={() => settingsDialog.close()} />
    </div>
    {#if settingsOpen}<Preferences {host} {inventory} {tablePreferences} {printWarnings} {setPrintWarnings} bind:busy={settingsBusy} />{/if}
  </dialog>
  <dialog class="help-dialog" bind:this={helpDialog} aria-label={t('helpAbout')} onpointerdown={dismissOnBackdrop}>
    <div class="dialog-heading">
      <div class="help-brand">
        {@render spoolArt('#f47e45')}
        <div><h2>{t('helpAbout')}</h2><p class="help-identity"><strong>Spoolman Connect</strong>{#if data.installedVersion} <small>v{data.installedVersion}</small>{/if}</p></div>
      </div>
      <IconButton label={t('close')} icon="close" onclick={() => helpDialog.close()} />
    </div>
    <nav class="help-links" aria-label={t('helpAbout')}>
      {#each [['helpProject',''], ['helpChangelog','/blob/main/CHANGELOG.md'], ['helpUpdates','/releases/latest'], ['helpDocumentation','/blob/main/README.md']] as [label, path] (label)}
        <a href={'https://github.com/TomateMozzarella/spoolman-connect' + path} target="_blank" rel="noopener noreferrer">{t(label)} <span aria-hidden="true">↗</span></a>
      {/each}
    </nav>
    {#each [['helpAssignTitle','helpAssignText'], ['preflightTitle','helpPrintText'], ['backupTitle','helpBackupText']] as [title, body] (title)}
      <details><summary>{t(title)}</summary><p>{t(body)}</p></details>
    {/each}
  </dialog>
  <dialog bind:this={bookingDialog} aria-label={t(bookingRow?.pending_mm > 0 ? 'pendingTitle' : 'openUsage')} onpointerdown={dismissOnBackdrop}>
    <div class="dialog-heading">
      <div><h2>{t(bookingRow?.pending_mm > 0 ? 'pendingTitle' : 'openUsage')}</h2>
        {#if bookingRow}<p class="muted">{bookingRow.name || bookingRow.device} · {toolLabel(bookingRow.tool)}</p>{/if}
      </div>
      <IconButton label={t('close')} icon="close" onclick={() => bookingDialog.close()} />
    </div>
    {#if writeError}<p role="alert">{writeError}</p>{/if}
    {#if bookingRow?.pending_mm > 0}
      <dl class="pending-details">
        <div><dt>{t('spool')}</dt><dd>{pendingSpoolID}{pendingSpoolName ? ` · ${pendingSpoolName}` : ''}</dd></div>
        <div><dt>{t('pendingLength')}</dt><dd>{usageAmount(bookingRow.pending_mm, pendingSpoolID)}</dd></div>
        <div><dt>{t('pendingReason')}</dt><dd>{t(pendingReasons[bookingRow.pending_reason] ?? 'pendingUnconfirmed')}</dd></div>
      </dl>
      <p class="pending-help">{t(bookingRow.pending_reason === 'offline' ? 'pendingWaitingHelp' : 'reconcileChoiceHelp')}</p>
      {#if bookingRow.pending_last_used_hint}<p class="pending-help">{t('pendingLastUsedHint')}</p>{/if}
      {#if bookingRow.pending_reason !== 'offline'}
        <label class="review-check">
          <input type="checkbox" checked={verifiedBookingVersion === bookingRow.version}
            onchange={(event) => verifiedBookingVersion = event.currentTarget.checked ? bookingRow.version : undefined} />
          <span class="review-checkmark" aria-hidden="true"></span>
          {t('missingDebitVerified')}
        </label>
      {/if}
      <div class="pending-actions">
        <form method="dialog"><button type="submit">{t('cancel')}</button></form>
        {#if bookingRow.pending_reason !== 'offline'}
          <button type="button" disabled={saving || loading || positionsError}
            onclick={() => save(bookingRow, 0, true)}>{t('alreadyBooked')}</button>
          <button class="primary" type="button" disabled={verifiedBookingVersion !== bookingRow.version || saving || loading || positionsError || connection !== 'ready'}
            onclick={() => save(bookingRow, 0, true, false, '', true)}>{t('retryDebit')}</button>
        {/if}
      </div>
    {:else if !openUsage.length}
      <p role="status">{t('noOpenUsage')}</p>
    {:else}
      {#if bookingRow}
        <p class="current-spool">
          <small class="muted">{t('currentSpool')}</small>
          <strong>{bookingRow.spool_id
            ? spoolIdentity(spools.find((spool) => spool.id === bookingRow.spool_id), bookingRow.spool_id)
            : t('unassigned')}</strong>
        </p>
      {/if}
      <ul class="usage-list">
        {#each openUsage as [print, usage] (print)}
          {@const bookingKey = JSON.stringify([bookingTool, print])}
          <li>
            <div class="usage-row">
              <div class="usage-file">
                <strong>{print ? usage.name || t('unnamedPrint') : t('unbookedUsage')}</strong>
                {#if /^\d{19}$/.test(print)}<small class="muted">{printDate.format(Number(print) / 1e6)}</small>{/if}
              </div>
              <span class="usage-length">{usageAmount(usage.mm, confirming === bookingKey ? bookingSpool : 0)}</span>
              <button type="button" aria-expanded={confirming === bookingKey} disabled={saving || connection !== 'ready'}
                onclick={() => { bookingSpool = 0; confirming = confirming === bookingKey ? '' : bookingKey; }}>{t('chooseSpool')}</button>
            </div>
            {#if confirming === bookingKey}
              <div class="usage-form">
                <label>{t('bookingSpool')}
                  <SelectMenu label={t('bookingSpool')} bind:value={bookingSpool} options={[
                    {value:0,label:t('chooseSpool')},
                    ...spools.map((spool) => ({value:spool.id,label:spoolIdentity(spool)})),
                  ]} />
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
  <dialog bind:this={bookingGroupDialog} class="booking-group-dialog" aria-label={t('individualBookingsTitle')}
    onpointerdown={dismissOnBackdrop} onclose={() => bookingGroup = []}>
    <header class="dialog-heading">
      <div>
        <h2>{t('individualBookingsTitle')}</h2>
        {#if bookingGroup.length}
          {@const id = bookingGroup[0].spool_id}
          {@const spool = spoolsById.get(id)}
          <p class="muted group-spool-meta">
            {#if spool}<SpoolIcon filament={spool.filament} {t} showName />{/if}
            <span>{[String(id), spool?.filament.material, bookingGroup[0].row.name || bookingGroup[0].row.device, toolLabel(bookingGroup[0].row.tool)].filter(Boolean).join(' · ')}</span>
          </p>
        {/if}
      </div>
      <IconButton label={t('close')} icon="close" onclick={() => bookingGroupDialog.close()} />
    </header>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (Scrollable booking list needs keyboard focus.) -->
    <div class="booking-group-scroll" tabindex="0" role="region" aria-label={t('individualBookingsTitle')}>
      <ul class="booking-group-list">
        {#each bookingGroup as sample}
          {@const at = Date.parse(sample.at)}
          <li>
            {#if Number.isFinite(at)}<time datetime={sample.at}>{bookingDate.format(at)}</time>
            {:else}<span class="muted">{t('bookingTimeUnknown')}</span>{/if}
            <strong>{usageAmount(sample.mm, sample.spool_id, sample.grams)}</strong></li>
        {/each}
      </ul>
    </div>
  </dialog>
  <dialog bind:this={details} class="spool-details" aria-label={t('filamentDetails')} onpointerdown={(event) => { if (!editingSpool) dismissOnBackdrop(event); }}
    oncancel={(event) => { if (editingSpool) event.preventDefault(); }}>
    {#if detail}
      <header class="dialog-heading">
        <div class="detail-title">
          {@render spoolArt(color(detail))}
          <div>
            <h2>{[detail.filament.vendor?.name, detail.filament.name].filter(Boolean).join(' · ')} <small class="muted">{detail.id}</small></h2>
            <p class="muted">{[detail.filament.material, detail.filament.diameter != null && detail.filament.diameter + ' mm', placementLabel(detail)].filter(Boolean).join(' · ')}</p>
          </div>
        </div>
        <div class="actions">
          <IconButton label={t('favoriteSpool') + ' ' + detail.id} icon="star" pressed={favorites.includes(detail.id)}
            onclick={() => inventory.toggleFavorite(detail.id)} />
          {#if canEdit}
            <IconButton label={t('adjustWeight')} icon="scale" onclick={adjustWeight}
              disabled={editingSpool || !(detail.initial_weight > 0) || connection !== 'ready'} />
          {/if}
          <IconButton label={t('close')} icon="close" disabled={editingSpool} onclick={() => details.close()} />
        </div>
      </header>
      <TabStrip label={t('spool')} selected={detailTab} onchange={selectDetailTab}
        items={['filamentDetails','spoolHistory'].map((id) => ({id, label:t(id)}))} />
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (Scrollable tab body needs keyboard focus.) -->
      <div class="detail-body" bind:this={detailBody} tabindex="0">
      {#if detailTab === 'spoolHistory'}
        <section class="spool-history" aria-label={t('spoolHistory')}>
          {#if positionsError}
            <p role="status">{t('positionsError')}</p>
          {:else if !detailHistory.length}
            <p>{t(loading ? 'loading' : 'noSpoolHistory')}</p>
          {:else}
            <ol>
              {#each pageRows(detailHistory, currentDetailHistoryPage, detailHistorySize) as entries}
                {@const entry = entries[0]}
                <li>
                  <div class="spool-history-print">
                    {#if entries.length > 1}
                      {@render tableDetailLink(t('usageOutsidePrint'), () => showBookingGroup(entries))}
                    {:else}
                      <strong>{entry.name || t(entry.job ? 'unnamedPrint' : 'usageOutsidePrint')}</strong>
                    {/if}
                    <small>{entry.row.name || entry.row.device} · {toolLabel(entry.row.tool)}</small>
                  </div>
                  <div class="spool-history-amount">
                    <strong>{entries.length > 1 ? groupedUsageAmount(entries) : usageAmount(entry.mm, entry.spool_id, entry.grams)}</strong>
                    <small>{t('booking_' + entry.state)}</small>
                  </div>
                  {#if Number.isFinite(Date.parse(entry.at))}
                    <time datetime={entry.at}>{printDate.format(Date.parse(entry.at))}</time>
                  {/if}
                </li>
              {/each}
            </ol>
            {@render pagination(currentDetailHistoryPage, detailHistoryPages, (page) => detailHistoryPage = page)}
          {/if}
        </section>
      {:else}
      <div class="detail-weight">
        <div class="detail-mass-line">
          <div><strong>{weight(detail.remaining_weight)}</strong>
            {#if remainingFraction(detail) !== null}
              <small class="muted">{t('remainingOf').replace('{weight}', weight(detail.initial_weight))}</small>
            {/if}
          </div>
          {#if remainingFraction(detail) !== null}
            <small class="muted">{t('consumedWeight')} · {weight(Math.max(0, detail.initial_weight - detail.remaining_weight))}</small>
          {/if}
        </div>
        {#if remainingFraction(detail) !== null}
          <div class="fill-level" style:--spool-color={color(detail)}>
            <progress max={1} value={remainingFraction(detail)} aria-label={t('weight')}></progress>
          </div>
        {/if}
      </div>
      <div class="detail-columns">
        <section>
          <h3>{t('spool')}</h3>
          <dl>
            <div><dt>{t('location')}</dt><dd>{#if canEdit}<input aria-label={t('location')} maxlength="256" bind:value={editLocation} disabled={editingSpool} />{:else}{detail.location || '—'}{/if}</dd></div>
            <div><dt>{t('mountedAt')}</dt><dd>{placementLabel(detail)}</dd></div>
            <div><dt>{t('lastUsed')}</dt><dd>{lastUsed(detail)}</dd></div>
            {#if Number.isFinite(Date.parse(detail.first_used))}
              <div><dt>{t('firstUsed')}</dt><dd>{printDate.format(Date.parse(detail.first_used))}</dd></div>
            {/if}
          </dl>
          <div class="detail-note">
            {#if canEdit}
              <label>{t('spoolNote')}
                <textarea maxlength="256" bind:value={editComment} disabled={editingSpool} placeholder={t('spoolNoteHint')}></textarea>
              </label>
            {:else if detail.comment}
              <span class="muted">{t('spoolNote')}</span><p>{detail.comment}</p>
            {/if}
          </div>
        </section>
        <section>
          <div class="detail-section-heading">
            <h3>{t('filamentTitle')}</h3>
            {#if spoolmanURL}<a href={spoolmanURL + '/spool/show/' + detail.id} target="_blank" rel="noopener noreferrer">{t('openSpoolman')} ↗</a>{/if}
          </div>
          <dl>{#each facts(detail.filament) as [key, value]}
            <div><dt>{t(key)}</dt><dd>{#if key === 'color'}<span class="swatch" style:background={color(detail)}></span> {/if}{value}</dd></div>
          {/each}</dl>
        </section>
      </div>
      {#if related.length > 1}
        <details class="related-details"><summary>{t('reels')} ({related.length})</summary>
          <ul class="related">{#each related as spool (spool.id)}
            <li><strong>{spool.id}</strong> {weight(spool.remaining_weight)} · {spool.location || '—'} · {placementLabel(spool)}</li>
          {/each}</ul>
        </details>
      {/if}
      {#if editError && !weightDialog?.open}<p role="alert">{editError}</p>{/if}
      {#if canEdit}
        <div class="detail-actions">
          <button type="button" disabled={editingSpool || positionsError || connection !== 'ready' || placements.has(detail.id)}
            onclick={() => editInventory(true)}>{t('archiveSpool')}</button>
          {#if placements.has(detail.id)}<small class="muted">{t('archiveInUse')}</small>{/if}
          <button type="button" class="primary" disabled={editingSpool || connection !== 'ready' || (editLocation === originalLocation && editComment === originalComment)}
            onclick={() => editInventory()}>{t('saveInventory')}</button>
        </div>
      {/if}
      {/if}
      </div>
    {/if}
  </dialog>
  <dialog class="spool-picker" bind:this={pickerDialog} aria-labelledby="spool-picker-title"
    onpointerdown={(event) => { if (!saving) dismissOnBackdrop(event); }}
    oncancel={(event) => { if (saving) event.preventDefault(); }}
    onclose={() => { pickerKey = ''; quickDevice = ''; }}>
    {#if pickerRow}
      <div class="dialog-heading">
        <h2 id="spool-picker-title">{t('preflightSpoolFor')} {toolLabel(pickerRow.tool)}</h2>
        <IconButton label={t('close')} icon="close" disabled={saving} onclick={() => pickerDialog.close()} />
      </div>
      <p class="muted">{[pickerRow.name || pickerRow.device, currentSpool && currentSpool.filament.name + ' ' + currentSpool.id].filter(Boolean).join(' · ')}</p>
      <SpoolSearch {t} bind:input={pickerInput} bind:value={pickerSearch} disabled={saving}
        showFavorites={pickerLayout.favorites} bind:onlyFavorites={pickerFavorites} />
      <div class="picker-filters">
        {#each [{key:'material', value:pickerMaterial}, {key:'color', value:pickerColor}, {key:'vendor', value:pickerVendor}] as filter (filter.key)}
          <label>{t(filter.key)}
            <SelectMenu label={t(filter.key)} value={filter.value} disabled={saving} height="2.45rem" onchange={(next) => {
              if (filter.key === 'material') pickerMaterial = next;
              else if (filter.key === 'color') pickerColor = next;
              else pickerVendor = next;
            }} options={[{value:'',label:t('all')}, ...(filterOptions.find((entry) => entry.key === filter.key)?.options ?? [])]} />
          </label>
        {/each}
      </div>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (Allow keyboard users to scroll results.) -->
      <div class="picker-results" role="region" aria-label={t('pickerResults')} tabindex="0">
        {#each pickerGroups as group (group.label)}
          {#if group.items.length}
            <h3>{t(group.label)}</h3>
            {#each group.items as spool (spool.id)}
              <SpoolOption {spool} favorite={pickerLayout.favorites && favorites.includes(spool.id)} selected={selectedCandidate === spool.id}
                disabled={saving || pickerRow.spool_id === spool.id} onclick={() => selectedCandidate = spool.id} />
            {/each}
          {/if}
        {/each}
        {#if !pickerResults.length}<p role="status">{t('noResults')}</p>{/if}
      </div>
      {#if writeError}<p role="alert">{writeError}</p>{/if}
      <div class="actions">
        {#if candidate}<small class="muted">{candidate.filament.name} · {candidate.id}</small>{/if}
        <button type="button" disabled={saving} onclick={() => pickerDialog.close()}>{t('cancel')}</button>
        <button type="button" class="primary" disabled={saving || !candidate || candidate.id === pickerRow.spool_id || pickerRow.pending_mm > 0 || pickerRow.switch_needs_pause || connection !== 'ready' || positionsError}
          onclick={() => candidate && pickerRow && save(pickerRow, candidate.id)}>{t('assign')}</button>
      </div>
    {/if}
  </dialog>
  <dialog class="weight-dialog" bind:this={weightDialog} aria-label={t('adjustWeight')}
    oncancel={(event) => { if (editingSpool) event.preventDefault(); }}>
    <form onsubmit={(event) => { event.preventDefault(); void editInventory(false, true); }}>
      <div class="dialog-heading">
        <h2>{t('adjustWeight')}</h2>
        <IconButton label={t('close')} icon="close" disabled={editingSpool} onclick={() => { editError = ''; weightDialog.close(); }} />
      </div>
      {#if detail}
        <p class="weight-subtitle muted">{[detail.filament.vendor?.name, detail.filament.name, String(detail.id)].filter(Boolean).join(' · ')}</p>
      {/if}
      <label>{t('remainingFilament')}
        <span class="weight-field">
          <input type="number" inputmode="decimal" min="0" max={detail?.initial_weight} step="any" required bind:value={editWeight} disabled={editingSpool} aria-describedby="spoolman-weight-help" />
          <span aria-hidden="true">g</span>
        </span>
      </label>
      <p class="muted" id="spoolman-weight-help">{t('weightWithoutSpool')}</p>
      {#if editError && weightDialog?.open}<p role="alert">{editError}</p>{/if}
      <div class="actions"><button type="button" disabled={editingSpool} onclick={() => { editError = ''; weightDialog.close(); }}>{t('cancel')}</button>
        <button type="submit" class="primary" disabled={editingSpool || !Number.isFinite(editWeight) || editWeight === originalWeight}>{t('saveWeight')}</button></div>
    </form>
  </dialog>
  <footer>{t('attribution')}</footer>
</section>

{#snippet inventoryAssignment(spool)}
  <div class="assignment-actions">
    <button type="button" disabled={!target || target.switch_needs_pause || target.spool_id === spool.id || saving || positionsError || connection !== 'ready'}
      aria-label={t(target?.spool_id === spool.id ? 'assigned' : 'assign') + ' ' + spool.filament.name + ' ' + spool.id}
      onclick={() => target && save(target, spool.id)}>{t(target?.spool_id === spool.id ? 'assigned' : 'assign')}</button>
    {#if !target}<ActionInfo text={t('needsTarget')} />
    {:else if target.switch_needs_pause}<ActionInfo text={t('pauseRequired')} />{/if}
  </div>
{/snippet}

{#snippet favoriteButton(spool)}
  <button type="button" class="favorite" aria-label={t('favoriteSpool') + ' ' + spool.id}
    aria-pressed={favorites.includes(spool.id)} onclick={() => inventory.toggleFavorite(spool.id)}>
    {@render favoriteIcon()}
  </button>
{/snippet}

{#snippet favoriteIcon()}
  <svg class="favorite-icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
    <path d="m12 2.8 2.8 5.7 6.3.9-4.5 4.4 1 6.2-5.6-2.9-5.6 2.9 1-6.2-4.5-4.4 6.3-.9Z" />
  </svg>
{/snippet}

{#snippet fillLevel(spool)}
  {@const fraction = remainingFraction(spool)}
  <div class="fill-level" style:--spool-color={spool ? color(spool) : undefined}>
    <span>{weight(spool?.remaining_weight)}{#if fraction !== null} <small class="muted">/ {weight(spool.initial_weight)}</small>{/if}</span>
    {#if fraction !== null}
      <progress max={1} value={fraction} aria-label={t('weight')}></progress>
    {/if}
  </div>
{/snippet}

{#snippet spoolArt(filament)}
  <span class="spool-art" style:--material-colour={filament} aria-hidden="true">
    <span class="spool-light">{@html spoolPos}</span>
    <span class="spool-dark">{@html spoolNeg}</span>
  </span>
{/snippet}

<style>
  td.history-group-title { padding:0; }
  .history-group-title > small { padding:0 .8rem .45rem; }
  .booking-group-dialog { width:min(34rem,calc(100% - 1.5rem)); overflow:hidden; }
  .booking-group-dialog[open] { display:grid; grid-template-rows:auto minmax(0,1fr); }
  .booking-group-dialog .dialog-heading { display:grid; grid-template-columns:minmax(0,1fr) auto; align-items:start; }
  .booking-group-dialog .dialog-heading p { margin:0; overflow-wrap:anywhere; }
  .group-spool-meta { display:flex; align-items:center; gap:.35rem; --spool-icon-size:1.75rem; }
  .booking-group-scroll { min-height:0; max-height:min(28rem,60dvh); overflow:auto;
    overscroll-behavior:contain; scrollbar-width:thin; }
  .booking-group-list { margin:0; padding:0; list-style:none; border:1px solid var(--border,#8884); border-radius:.6rem; }
  .booking-group-list li { display:flex; flex-wrap:wrap; justify-content:space-between; gap:.4rem .8rem; padding:.6rem .75rem; }
  .booking-group-list li + li { border-top:1px solid var(--border,#8884); }
  .booking-group-list time { opacity:.78; }
  .booking-group-list strong { font-variant-numeric:tabular-nums; white-space:nowrap; }
  .spool-history { padding-block-start:.9rem; }
  .spool-history ol { margin:0; padding:0; list-style:none; border:1px solid var(--border,#8884); border-radius:.65rem; }
  .spool-history li { display:grid; grid-template-columns:minmax(0,1.5fr) minmax(0,1fr) auto; gap:.4rem .8rem;
    align-items:center; padding:.65rem .8rem; overflow-wrap:anywhere; }
  .spool-history li + li { border-top:1px solid var(--border,#8884); }
  .spool-history li small, .spool-history li time { display:block; font-size:.8rem; opacity:.76; }
  .spool-history .filament-link { padding-inline:0; }
  .spool-history li time { text-align:end; }
  .spool-history-amount strong { font-variant-numeric:tabular-nums; }
  @media (max-width:560px) {
    .spool-history li { grid-template-columns:minmax(0,1fr) minmax(0,auto); }
    .spool-history .filament-link { white-space:normal; overflow-wrap:anywhere; }
    .spool-history li time { grid-column:1 / -1; }
  }
  .dashboard-skeleton { display:grid; gap:1.1rem; margin-top:.65rem; }
  .dashboard-skeleton div { display:grid; gap:.6rem; padding:1rem; min-height:9rem;
    border:1px solid var(--border,#777); border-radius:.75rem; }
  .dashboard-skeleton i { display:block; height:1rem; max-width:32rem; border-radius:.4rem; background:var(--muted,#8883); }
  .dashboard-skeleton i:first-child { width:42%; }
  .dashboard-skeleton i:nth-child(2) { width:78%; }
  .workspace { box-sizing: border-box; width: 100%; min-width: 0; padding: clamp(.75rem, 1.5vw, 1.75rem); color: var(--foreground, inherit); }
  header, .inventory-header, .tool-head, .actions { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: .6rem 1rem; }
  header { margin-bottom: 1.3rem; }
  h1 { font-size: 1.6rem; font-weight: 650; margin: 0; }
  h2 { font-size: 1.05rem; font-weight: 650; margin: 0 0 .45rem; }
  h3 { font-size: .95rem; margin: 0; font-weight: 650; }
  h4 { font-size: .9rem; margin: 0; font-weight: 600; }
  .notice, article, .table-scroll { background: var(--surface, transparent); border: 1px solid var(--border, #777); border-radius: .75rem; }
  .notice { max-width: 42rem; padding: 1.35rem; border-inline-start: .24rem solid var(--primary, #e85d28); }
  .notice p { margin: 0 0 1rem; }
  .initial-load { max-width:none; padding-block-start:clamp(1.15rem, 3vw, 2rem); }
  progress { display: block; width: 100%; margin-top: .75rem; accent-color: var(--primary, #ff6b35); }
  .actions { justify-content: flex-start; }
  .cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 16rem), 1fr)); gap: .8rem; align-items: stretch; grid-auto-rows:1fr; }
  .cards.compact { grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr)); gap: .55rem; }
  .cards.compact article { gap: .4rem; padding: .65rem; }
  .cards.compact .spool-face { grid-template-rows: 3.45rem repeat(3, minmax(1.4rem, auto)); gap: .1rem; }
  .cards.compact .spool-art { height: 3.45rem; width: 4.75rem; }
  .cards.compact .card-actions button { font-size: .85rem; padding: .3rem .5rem; }
  .printers { display: grid; gap: .95rem; }
  .printer { display: grid; grid-template-columns: minmax(7rem, 11rem) minmax(0, 1fr); gap: .9rem; min-width: 0; border: 1px solid var(--border, #777); border-radius: .85rem; padding: .8rem; scroll-snap-align: start; }
  .printer-heading { display: flex; align-items: center; gap: .75rem; flex-wrap: wrap; }
  .printer-heading { flex-direction: column; justify-content: center; align-items: center; align-self: stretch; text-align: center; padding: .55rem .55rem 0; }
  .printer-actions { display:grid; gap:.45rem; width:100%; margin-top:auto; }
  .printer-heading img { object-fit: contain; width: min(100%, 7.5rem); height: 7.5rem; }
  @media (max-width: 640px) {
    .printer { grid-template-columns: minmax(0, 1fr); }
    .printer-heading { flex-direction: row; justify-content: flex-start; text-align: start; }
    .printer-heading img { width: 3rem; height: 3rem; }
    .printer-actions { grid-template-columns:repeat(2,minmax(0,1fr)); }
  }
  article { min-width: 0; padding: .9rem; display: flex; flex-direction: column; gap: .65rem; }
  .muted, footer { color: var(--muted-foreground, inherit); }
  .spool-face { display: grid; justify-items: center; text-align: center; grid-template-rows: 5rem repeat(3, minmax(1.4rem, auto)); gap: .18rem; min-width: 0; }
  .spool-face > :is(strong, .muted) { max-width: 100%; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .tracking { font-size: .8rem; padding: .35rem .55rem; border-radius: .25rem; background: var(--muted, transparent); margin: auto 0 0; }
  /* Equal side columns center the spool; the left one gives way when a long ID needs more room. */
  .spool-art-row { display: grid; grid-template-columns: minmax(0, 1fr) auto minmax(max-content, 1fr); align-items: center;
    column-gap: .3rem; justify-self: stretch; }
  .spool-art-row > .spool-art { grid-column: 2; }
  .spool-number { justify-self: start; white-space: nowrap; font-weight: 700; font-variant-numeric: tabular-nums; }
  .tool-weight { width:100%; min-height:2.45rem; margin-bottom:.55rem; }
  .empty-tool .tool-weight { visibility:hidden; }
  .tool-action-row { display:flex; gap:.3rem; align-items:center; }
  .tool-action-row > button { flex:1 1 0; min-width:0; min-height:2.55rem; overflow-wrap:anywhere; }
  .available { border-inline-start: .2rem solid #368463; }
  label { display: grid; gap: .3rem; font-size: .85rem; }
  button, input, .action { font: inherit; color: var(--foreground, inherit); background: var(--background, transparent); border: 1px solid var(--border, #777); border-radius: .5rem; padding: .45rem .65rem; }
  button, .action { cursor: pointer; display: inline-block; text-decoration: none; font-weight: 600; }
  button:disabled { opacity: .65; cursor: default; }
  :is(button, input, a):focus-visible { outline: 2px solid var(--ring, #e85d28); outline-offset: 2px; }
  .primary { color: var(--primary-foreground, #151515); background: var(--primary, #ff6b35); }
  .inventory-header { margin: 1.65rem 0 .7rem; }
  .filters { display: flex; flex-wrap: wrap; gap: .6rem; align-items: end; margin-bottom: .8rem; }
  .filters label { min-width: 7.5rem; max-width: 100%; }
  .filters input { width: min(100%, 17rem); }
  .inventory-search { display:flex; align-items:center; position:relative; }
  .inventory-search input { width:100%; padding-inline-end:2.5rem; }
  .inventory-search .inventory-star { position:absolute; inset-inline-end:.15rem; }
  .desktop-filters { display:contents; }
  .filter-trigger { display:none; }
  .filter-trigger svg { width:1.2rem; height:1.2rem; display:block; }
  .filter-dialog form { display:grid; gap:.7rem; }
  .filter-actions { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:.5rem; }
  .filter-actions button { min-height:2.75rem; white-space:normal; overflow-wrap:anywhere; }
  button.filter-reset { justify-self:start; border:0; background:transparent; color:inherit; text-decoration:underline; }
  .filter-dialog-head { display:flex; align-items:center; justify-content:space-between; gap:.5rem; margin-bottom:.8rem; }
  .filter-dialog-head h2 { margin:0; }
  button.filter-favorite { width:2.75rem; min-height:2.75rem; flex:none; }
  .help-identity { display:flex; align-items:baseline; gap:.6rem; }
  .help-links { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:.5rem; margin:.9rem 0; }
  .help-links a { display:flex; justify-content:space-between; align-items:center; gap:.5rem; padding:.65rem; color:inherit; overflow-wrap:anywhere;
    text-decoration:none; border:1px solid var(--border,#777); border-radius:.4rem; }
  .help-links a:hover { border-color:var(--primary,#ef7c45); }
  .help-dialog details { border-top:1px solid var(--border,#777); padding:.75rem 0; }
  .help-brand { display:flex; gap:.75rem; align-items:center; }
  .help-brand .spool-art { width:3.1rem; height:3.1rem; padding:.3rem; border-radius:.55rem; background:var(--muted, #7772); }
  .help-dialog summary { cursor:pointer; font-weight:600; }
  .print-state { width:fit-content; color:var(--foreground,inherit); background:var(--muted,transparent);
    border:1px solid var(--primary,#ef7c45); padding:.3rem .6rem; border-radius:.4rem; font-size:.8rem; }
  .filters :is(input, button) { box-sizing: border-box; height: 2.65rem; line-height: 1.2; font-size: .875rem; }
  .column-sort { padding: 0; border: 0; background: transparent; white-space: nowrap; }
  .card-actions { position: relative; display: grid; gap: .4rem; }
  .card-actions button { width: 100%; }
  .release-button:disabled { opacity: .5; }
  .target-tool { border-color: #ef7c45; box-shadow: inset 0 0 0 1px #ef7c45; }
  .printer-tools { display:grid; min-width: 0; }
  [aria-expanded="true"] { border-color: var(--ring, #e85d28); }
  .dialog-heading { display: flex; align-items: center; gap: 1rem; }
  .usage-history { margin-block: 1rem; }
  .history-pages { display:flex; flex-wrap:wrap; gap:.35rem; align-items:center; justify-content:center; margin-top:.8rem; }
  .history-pages button[aria-current="page"] { border-color:#ef7c45; }
  .history-table { min-width:50rem; }
  .history-table th:nth-child(1) { width:28%; }
  .history-table th:nth-child(2) { width:22%; }
  .history-table th:nth-child(3) { width:16%; }
  .history-table th:nth-child(4) { width:12%; }
  .history-table th:nth-child(5) { width:22%; }
  .history-table td { white-space:normal; overflow-wrap:anywhere; }
  .history-table small { display:block; opacity:.72; }
  .history-table .history-spool { display:flex; align-items:baseline; gap:.3rem; padding:.2rem .25rem;
    white-space:normal; overflow-wrap:anywhere; }
  .history-spool .swatch { flex:none; }
  .history-spool small { display:inline; white-space:nowrap; }
  .assignment-cell { text-align:center; }
  .assignment-actions { display:flex; align-items:center; justify-content:center; gap:.3rem; }
  .assignment-actions > button { white-space:nowrap; padding-inline:.55rem; overflow-wrap:normal; }
  td.filament-cell { padding: 0; }
  .filament-link { display: block; box-sizing: border-box; width: 100%; padding: .65rem .8rem; border: 0; background: transparent; text-align: start; }
  .filament-link:is(:hover,:focus-visible) { background:var(--muted, transparent); }
  .filament-link:focus-visible { outline:none; }
  .link-glyph { margin-inline-start: .5rem; color: var(--muted-foreground, inherit); }
  dialog { position: fixed; inset: 0; margin: auto; box-sizing: border-box; color: var(--foreground, CanvasText); background: var(--surface, Canvas); border: 1px solid var(--border, #777); border-radius: .8rem; width: min(48rem, calc(100% - 2rem)); height: fit-content; max-height: calc(100dvh - 2rem); overflow: auto; padding: clamp(1rem, 3vw, 1.6rem); box-shadow: 0 1.2rem 4rem #0005; }
  dialog::backdrop { background: #0008; }
  .settings-dialog { width:min(73rem,calc(100% - 2rem)); height:min(46rem,calc(100dvh - 2rem)); overflow:hidden; }
  .settings-dialog[open] { display:grid; grid-template-rows:auto minmax(0,1fr); }
  :global([data-spoolman-dashboard]), :global([data-spoolman-dashboard] *),
  :global(:where(html,body,main,div,section):has([data-spoolman-dashboard])) { scrollbar-width:none; }
  header .actions > :is(button,.version-update) { box-sizing:border-box; height:2.5rem; line-height:1; }
  .settings-trigger,.help-trigger { width:2.5rem; font-size:1.15rem; }
  .page-title { display:flex; flex-wrap:wrap; align-items:baseline; gap:.4rem .65rem; }
  .installed-version { font-size:.8rem; opacity:.65; white-space:nowrap; }
  .version-update { display:inline-flex; align-items:center; white-space:nowrap; color:#f47e45; font-size:.8rem; text-decoration:none; padding:.3rem .5rem; border:1px solid currentColor; border-radius:.35rem; }
  a.version-update:is(:hover,:focus-visible) { text-decoration:none; background:color-mix(in srgb,currentColor 14%,transparent); }
  @media (prefers-reduced-motion:no-preference) {
    .version-update { animation:version-pop .36s ease-out; }
  }
  @keyframes version-pop {
    0% { transform:scale(.88); opacity:.5; }
    65% { transform:scale(1.05); }
    100% { transform:scale(1); opacity:1; }
  }
  .table-preferences { display:grid; min-width:0; gap:.65rem; margin:0; padding:.6rem 0 1.15rem; border:0; border-bottom:1px solid var(--border,#777); }
  .table-preferences legend { padding:0; font-size:1.05rem; font-weight:675; }
  .table-preferences p { margin:0; opacity:.8; }
  .table-preferences > div { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,16rem),1fr)); gap:.8rem 1rem; }
  .page-size { display:grid; gap:.35rem; min-width:0; }
  .dialog-heading { justify-content: space-between; margin-bottom: .85rem; }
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
  .review-check { position:relative; display:flex; align-items:center; gap:.5rem; margin-bottom:1rem; cursor:pointer; }
  .review-check input { position:absolute; inset-inline-start:0; width:1.15rem; height:1.15rem; margin:0; opacity:0; cursor:pointer; }
  .review-checkmark { display:grid; place-items:center; box-sizing:border-box; flex:none; width:1.15rem; height:1.15rem;
    border:1px solid var(--border,#777); border-radius:.25rem; background:var(--surface,Canvas); }
  .review-check input:checked + .review-checkmark { background:#f47e45; border-color:#f47e45; }
  .review-check input:checked + .review-checkmark::after { content:''; box-sizing:content-box; width:.28rem; height:.5rem;
    border:solid #211008; border-width:0 .13rem .13rem 0; transform:translateY(-.05rem) rotate(45deg); }
  .review-check input:focus-visible + .review-checkmark { outline:2px solid #f47e45; outline-offset:3px; }
  .current-spool { display: grid; gap: .2rem; margin: 0 0 .75rem; padding: .6rem .75rem; overflow-wrap: anywhere;
    border: 1px solid var(--border, #777); border-radius: .45rem; }
  .usage-list { list-style: none; margin: 0; padding: 0; }
  .usage-list li { border-block-start: 1px solid var(--border, #777); padding: .75rem 0; }
  .usage-row { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: .75rem; }
  .usage-file { min-width: 0; display: grid; gap: .2rem; overflow-wrap: anywhere; }
  .usage-length { white-space: nowrap; font-variant-numeric: tabular-nums; }
  .usage-form { display: flex; flex-wrap: wrap; align-items: end; gap: .75rem; margin-top: .65rem; }
  .usage-form label { display: grid; gap: .25rem; flex: 1; min-width: min(100%, 12rem); }
  @media (max-width: 520px) { .usage-row { grid-template-columns: minmax(0, 1fr) auto; } .usage-row button { justify-self: start; } }
  .dialog-heading p { margin: 0; }
  .dialog-heading h2 { font-size: 1.45rem; margin: .2rem 0 0; }
  .spool-art { display: block; width: 6.7rem; height: 5rem; flex: 0 0 6.7rem; }
  .spool-art > span { height: 100%; }
  .spool-light, :global(.dark) .spool-dark { display: block; }
  .spool-dark, :global(.dark) .spool-light { display: none; }
  dl { display: grid; flex: 1; grid-template-columns: repeat(auto-fit, minmax(min(100%, 8rem), 1fr)); gap: .75rem 1rem; margin: 0; }
  dt { color: var(--muted-foreground, inherit); font-size: .8rem; }
  dd { margin: 0; font-weight: 600; }
  .related { list-style:none; padding:0; }
  .related li { display: grid; grid-template-columns: auto auto 1fr; align-items: center; gap: .35rem .7rem; padding: .55rem 0; border-bottom: 1px solid var(--border, #777); }
  .table-scroll { overflow-x: auto; }
  table { width: 100%; min-width: 80rem; table-layout: fixed; border-collapse: collapse; text-align: left; }
  th:nth-child(1) { width: 7%; }
  th:nth-child(2) { width: 14%; }
  th:nth-child(3) { width: 7%; }
  th:nth-child(4) { width: 10%; }
  th:nth-child(5) { width: 12%; }
  th:nth-child(6) { width: 8%; }
  th:nth-child(7) { width: 15%; }
  th:nth-child(8) { width: 16%; }
  th:nth-child(9) { width: 11%; }
  th, td { box-sizing: border-box; }
  th, td, .filament-link { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  th, td { padding: .65rem .8rem; border-bottom: 1px solid var(--border, #777); }
  th { font-size: .82rem; background: var(--muted, transparent); }
  tr:last-child td { border-bottom: 0; }
  .swatch { display: inline-block; width: .85rem; height: .85rem; border-radius: .2rem; vertical-align: -.05em; margin-inline-end: .3rem; border: 1px solid var(--border, #777); }
  footer { font-size: .8rem; margin-top: 1.25rem; }
  .sync-control { position:relative; }
  .sync-control .icon-button { box-sizing:border-box; width:2.5rem; height:2.5rem; padding:0; display:grid; place-items:center; }
  .sync-control .sync-dot { position:absolute; inset:.15rem .15rem auto auto; width:.78rem; height:.78rem; min-width:0; min-height:0; padding:0; border:2px solid var(--background,Canvas); border-radius:50%; background:#de765f; }
  .sync-dot[data-status="syncCurrent"] { background:#65b895; }
  .sync-dot[data-status="syncWaiting"], .sync-dot[data-status="syncSetup"] { background:#e2a353; }
  .sync-tooltip { display:none; position:absolute; z-index:5; inset:100% 0 auto auto; width:max-content; max-width:15rem; padding:.55rem .7rem; font-size:.8rem; border:1px solid var(--border,#888); border-radius:.4rem; background:var(--background,Canvas); }
  .sync-tooltip small { display:block; margin-top:.25rem; }
  .sync-control:hover .sync-tooltip, .sync-control:focus-within .sync-tooltip, .sync-tooltip.sync-open { display:block; }
  @keyframes sync-spin { to { transform:rotate(360deg); } }
  @media(prefers-reduced-motion:no-preference) { .spinning { animation:sync-spin 1s linear infinite; } }
  button.favorite { border:0; background:transparent; padding:.23rem .4rem; font-size:1.2rem; min-width:2rem; color:var(--muted-foreground,inherit); line-height:1.25; }
  button.favorite { display:inline-grid; place-items:center; box-shadow:none; }
  button.favorite::before, button.favorite::after { content:none; }
  .favorite-icon { width:1.15rem; height:1.15rem; fill:none; stroke:currentColor; stroke-width:1.7; stroke-linejoin:round; }
  [aria-pressed="true"] > .favorite-icon { fill:currentColor; color:#f47e45; }
  button.favorite:hover { color:#f47e45; }
  button[aria-pressed="true"] { border-color:#f47e45; }
  .favorite[aria-pressed="true"] { color:#f47e45; }
  .workspace { container-type:inline-size; }
  .inventory-desktop { border:1px solid var(--border,#777); border-radius:.75rem; background:var(--surface,transparent); }
  .inventory-table { min-width:0; }
  .inventory-table .favorite-cell { width:2.4rem; padding-inline:.2rem; text-align:center; }
  .inventory-table th:nth-child(2) { width:6%; }
  .inventory-table th:nth-child(4) { width:7%; }
  .inventory-table th:nth-child(5) { width:9%; }
  .inventory-table th:nth-child(6) { width:12%; }
  .inventory-table th:nth-child(7) { width:9%; }
  .inventory-table th:nth-child(8) { width:10%; }
  .inventory-table th:nth-child(9) { width:10%; }
  .inventory-table th.assignment-cell { width:10rem; }
  .inventory-table :is(th,td,button) { white-space:normal; overflow-wrap:anywhere; }
  .inventory-table .assignment-actions > button { white-space:nowrap; overflow-wrap:normal; }
  .inventory-table :is(th,td) { padding-inline:clamp(.3rem,.75vw,.8rem); }
  .inventory-table .filament-cell { padding:0; }
  .inventory-table .filament-link { white-space:nowrap; overflow-wrap:normal; }
  .inventory-desktop th:first-child { border-start-start-radius:.7rem; }
  .inventory-desktop th:last-child { border-start-end-radius:.7rem; }
  .fill-level { display:grid; width:100%; min-width:0; gap:.3rem; font-variant-numeric:tabular-nums; }
  .fill-level progress { width:100%; height:.37rem; border:0; border-radius:.5rem; overflow:hidden; accent-color:var(--spool-color); }
  .fill-level progress::-webkit-progress-bar { background:var(--border,#666); }
  .fill-level progress::-webkit-progress-value { background:var(--spool-color); border-radius:.5rem; }
  .fill-level progress::-moz-progress-bar { background:var(--spool-color); }
  .spool-picker { width:min(42rem, calc(100% - 1.5rem)); }
  .spool-picker > :is(h2,p) { margin:0 0 .65rem; }
  .spool-picker input { width:100%; box-sizing:border-box; }
  .spool-picker .actions { justify-content:flex-end; padding-top:.75rem; border-top:1px solid var(--border,#777); }
  .spool-picker .actions small { margin-inline-end:auto; }
  .picker-filters { display:flex; align-items:end; flex-wrap:wrap; gap:.5rem; margin:.55rem 0; }
  .picker-filters label { flex:1 1 6rem; }
  .picker-filters button { box-sizing:border-box; height:2.45rem; font-size:.875rem; line-height:1.2; }
  .picker-results { display:grid; gap:.4rem; align-content:start; height:clamp(8rem, 33dvh, 20rem); overflow:auto; scrollbar-width:none; padding:.15rem; margin-bottom:.75rem; }
  .picker-preferences .picker-toggle { display:flex; flex-direction:row-reverse; justify-content:space-between; align-items:center;
    gap:.85rem; min-height:2.55rem; padding:.25rem .4rem; border-radius:.35rem; }
  .picker-toggle:hover { background:var(--muted,transparent); }
  .picker-toggle input { appearance:none; position:relative; flex:none; box-sizing:border-box; width:2.3rem; height:1.3rem; margin:0; padding:0;
    border:1px solid var(--border,#777); border-radius:1rem; background:var(--muted,#555); cursor:pointer; }
  .picker-toggle input::before { content:''; position:absolute; width:.82rem; height:.82rem; inset-block-start:.16rem;
    inset-inline-start:.18rem; border-radius:50%; background:var(--foreground,#eee); }
  .picker-toggle input:checked { background:#f47e45; border-color:#f47e45; }
  .picker-toggle input:checked::before { inset-inline-start:1.05rem; background:#211008; }
  .picker-results h3 { font-size:.8rem; color:var(--muted-foreground,inherit); margin:.35rem 0 .05rem; }
  .inventory-mobile { display:none; }
  .spool-details { width:min(65rem,calc(100% - 1.5rem)); height:min(46rem,calc(100dvh - 2rem));
    overflow:hidden; padding:clamp(1rem,2.1vw,1.9rem); }
  .spool-details[open] { display:grid; grid-template-rows:auto auto minmax(0,1fr); }
  .detail-body { min-width:0; min-height:0; overflow:auto; scrollbar-width:none; overscroll-behavior:contain; }
  .spool-details .dialog-heading { justify-content:space-between; }
  .spool-details .actions { justify-content:flex-end; flex-wrap:nowrap; gap:.35rem; }
  @media (max-width:560px) {
    .spool-details .dialog-heading { display:grid; grid-template-columns:minmax(0,1fr) auto; align-items:start; gap:.4rem; }
    .spool-details .actions { gap:0; }
    .spool-details .actions :global(button.icon) { width:2.25rem; height:2.4rem; }
    .spool-details .detail-title { gap:.4rem; }
    .spool-details .detail-title .spool-art { width:2.25rem; height:2.8rem; flex-basis:2.25rem; }
    .spool-details .detail-title h2 { font-size:1.12rem; }
    .spool-details .detail-title p { font-size:.8rem; }
  }
  .detail-title { display:flex; align-items:center; gap:.8rem; overflow-wrap:anywhere; }
  .detail-title h2,.detail-title p { margin:0; }
  .detail-title .spool-art { width:3.8rem; height:3.8rem; flex:0 0 3.8rem; }
  .detail-weight { margin:1rem 0; padding:1rem 0; border-block:1px solid var(--border,#888); font-size:1.65rem; font-weight:650; }
  .detail-weight small { font-size:.9rem; font-weight:400; }
  .detail-mass-line { display:flex; flex-wrap:wrap; justify-content:space-between; align-items:baseline; gap:.2rem .85rem; margin-bottom:.55rem; }
  .detail-mass-line strong { font-size:clamp(1.7rem,3vw,2.3rem); margin-inline-end:.4rem; }
  .detail-weight progress { height:.5rem; }
  .detail-columns { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:clamp(1rem,3.2vw,3rem); }
  .detail-section-heading { display:flex; flex-wrap:wrap; justify-content:space-between; align-items:baseline; gap:.15rem .65rem; }
  .detail-section-heading a { color:var(--primary,#ef7c45); font-size:.82rem; }
  .detail-columns h3 { margin:.25rem 0 .65rem; }
  .detail-columns dl, .inventory-mobile dl { margin:.4rem 0; }
  .detail-columns dl { grid-template-columns:minmax(0,1fr); gap:.2rem; }
  .detail-columns dl > div { display:grid; padding:.35rem 0; grid-template-columns:minmax(0,9rem) minmax(0,1fr); gap:.75rem; align-items:baseline; }
  .detail-columns dt { overflow-wrap:anywhere; }
  .detail-note { margin-top:1rem; overflow-wrap:anywhere; }
  .inventory-mobile dl > div { display:grid; grid-template-columns:minmax(0,1fr) minmax(0,1.3fr); gap:.45rem; align-items:start; padding:.35rem 0; }
  .detail-columns dt, .inventory-mobile dt { opacity:.76; }
  .detail-columns dd, .inventory-mobile dd { margin:0; overflow-wrap:anywhere; }
  .detail-columns input,.detail-columns textarea { box-sizing:border-box; font:inherit; width:100%; }
  .detail-columns textarea { resize:vertical; min-height:5.75rem; background:var(--background,Canvas); color:inherit; border:1px solid var(--border,#888); border-radius:.35rem; padding:.45rem; }
  .related-details,.detail-actions { border-top:1px solid var(--border,#888); margin-top:1rem; padding-top:.7rem; }
  .detail-actions { display:flex; align-items:center; gap:.55rem; flex-wrap:wrap; }
  .detail-actions button:last-child { margin-inline-start:auto; }
  .weight-dialog { width:min(28rem, calc(100% - 1.5rem)); }
  .weight-dialog form { display:grid; gap:.9rem; }
  .weight-dialog h2, .weight-dialog p { margin:0; }
  .weight-dialog .weight-subtitle { margin-top:-.55rem; }
  .weight-field { position:relative; display:block; }
  .weight-field input { width:100%; box-sizing:border-box; appearance:textfield; font-size:1.35rem; padding:.7rem 2.45rem .7rem .75rem; border-radius:.4rem; }
  .weight-field input::-webkit-inner-spin-button, .weight-field input::-webkit-outer-spin-button { appearance:none; margin:0; }
  .weight-field > span { position:absolute; inset:50% .85rem auto auto; transform:translateY(-50%); pointer-events:none; font-size:1rem; }
  .weight-field input:focus { outline:1px solid var(--ring,#ef7c45); outline-offset:-1px; border-color:var(--ring,#ef7c45); }
  .weight-dialog .actions { justify-content:flex-end; gap:.5rem; margin-top:.3rem; }
  @container (max-width: 46rem) {
    .inventory-filters { display:grid; grid-template-columns:minmax(0,1fr) auto; align-items:end; }
    .inventory-filters label { min-width:0; }
    .inventory-filters input { width:100%; }
    .desktop-filters { display:none; }
    .filter-trigger { display:flex; align-items:center; gap:.35rem; }
    .inventory-desktop { display:none; }
    .inventory-mobile { display:grid; gap:.6rem; }
    .inventory-mobile article { padding:.75rem; display:grid; gap:.5rem; }
    .inventory-mobile article header { display:grid; grid-template-columns:minmax(0,1fr) auto; gap:.4rem; margin:0; }
    .inventory-mobile .filament-link { width:auto; padding:.35rem 0; white-space:normal; overflow-wrap:anywhere; }
    .inventory-mobile .favorite { min-width:2.55rem; min-height:2.55rem; }
    .inventory-mobile article footer { display:flex; justify-content:space-between; align-items:center; margin:0; gap:.5rem; }
  }
  .tool-weight,.inventory-desktop td:has(.fill-level),.inventory-mobile .fill-level { container-type:inline-size; }
  @container (max-width: 10rem) {
    .tool-weight .fill-level :is(progress,small),.inventory-desktop .fill-level :is(progress,small) { display:none; }
    .inventory-mobile .fill-level :is(progress,small) { display:none; }
  }
  @media(max-width:760px) {
    .detail-columns { grid-template-columns:minmax(0,1fr); gap:1rem; }
    .detail-columns dl > div { grid-template-columns:minmax(0, 40%) minmax(0,1fr); }
  }
</style>

