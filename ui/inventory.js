import { indexJobUsage } from './job-usage-data.js';
import { createPersonalSettings } from './personal-settings.js';
import { defaultPickerLayout } from './filament.js';
import { collectReadPages, mergePosition, mergeUsage } from './read-pages.js';

const backupChunkSize = 512 * 1024;

export function createInventory(host) {
  const personal=createPersonalSettings(host);
  let snapshot = { rows: [], spools: [], loading: true, connection: '', positionsError: false, upstream: false, usageUnit: 'g', statisticsMode: '' };
  let indexedRows;
  let jobIndex;
  function readJobIndex(rows) {
    if (indexedRows !== rows) {
      indexedRows = rows;
      jobIndex = indexJobUsage(rows);
    }
    return jobIndex;
  }
  const favoriteKey = 'favorites';
  function readFavorites() {
    try {
      const ids = JSON.parse(personal.get(favoriteKey) || '[]');
      return Array.isArray(ids) ? ids.filter((id) => Number.isSafeInteger(id) && id > 0) : [];
    } catch { return []; }
  }
  const pickerLayoutKey = 'picker-layout';
  function readPickerLayout() {
    try {
      const value = JSON.parse(personal.get(pickerLayoutKey) || '{}');
      return {favorites:value.favorites !== false, recent:value.recent !== false,
        first:value.first === 'recent' ? 'recent' : 'favorites'};
    } catch { return defaultPickerLayout; }
  }

  function setPickerLayout(change) {
    const pickerLayout = {...readPickerLayout(), ...change};
    try { personal.set(pickerLayoutKey, JSON.stringify(pickerLayout)); } catch {}
  }

  function toggleFavorite(id) {
    const current=readFavorites();
    const favorites=current.includes(id) ? current.filter((favorite)=>favorite!==id) : [...current,id];
    try { personal.set(favoriteKey, JSON.stringify(favorites)); } catch {}
  }

  let pending;
  let lastAttempt = 0;
  let statisticsPending;
  let printerStatisticsPending;
  let versionPending;
  const listeners = new Set();

  function publish(change) {
    snapshot = { ...snapshot, ...change };
    for (const listen of listeners) listen(snapshot);
  }

  async function call(resource, body, spoolId) {
    try {return await callOnce(resource,body,spoolId);}
    catch(error) {
      if (!body && error.code==='spoolman-connect/READ_PAGE_CHANGED') return callOnce(resource,body,spoolId);
      throw error;
    }
  }

  function callOnce(resource, body, spoolId) {
    const fetchPage = (offset,prefix) => request(resource,body,spoolId,offset,prefix);
    if (!body && resource === 'spools') {
      const rolls = new Map();
      return collectReadPages(fetchPage, (item) => rolls.set(item.id,item), () => [...rolls.values()]);
    }
    if (!body && resource === 'positions') {
      const rows = new Map();
      const seenHistory = new Map();
      return collectReadPages(fetchPage, (item) => mergePosition(rows, seenHistory, item), () => [...rows.values()]);
    }
    if (!body && (resource === 'usage-statistics' || resource === 'usage-statistics/by-printer')) {
      const total = Object.create(null);
      const printers = new Map();
      return collectReadPages(fetchPage, (item) => mergeUsage(total, printers, item),
        () => resource === 'usage-statistics' ? total : {total, printers:[...printers.values()]});
    }
    return fetchPage();
  }

  function request(resource,body,spoolId,offset,prefix) {
    const positionOperation = {
      'positions/assignment': ['set-spoolman-assignment', 'PUT'],
      'positions/corrections': ['correct-spoolman-booking', 'POST'],
      'positions/bookings': ['book-spoolman-usage', 'POST'],
      'positions/pending/acknowledge': ['acknowledge-spoolman-booking', 'POST'],
      'positions/pending/retry': ['retry-spoolman-booking', 'POST'],
    }[resource];
    const operation = {
      id: spoolId ? 'edit-spoolman-spool' : positionOperation?.[0] ?? (body ? 'change-spoolman-position' : {
        spools: 'list-spoolman-spools', positions: 'list-spoolman-positions', 'print-policy': 'spoolman-print-policy',
        'inventory-policy': 'spoolman-inventory-policy',
        'usage-statistics': 'spoolman-usage-statistics',
        'usage-statistics/by-printer': 'spoolman-printer-usage-statistics',
      }[resource]),
      method: spoolId ? 'PATCH' : positionOperation?.[1] ?? (body ? 'POST' : 'GET'),
      path: `/api/v1/modules/${host.namespace}/${resource}${spoolId ? `/${spoolId}` : ''}`,
      response: 'json',
      anonymous: false,
    };
    if (body) operation.body = 'application/json';
    return host.client.transport.call(operation, body ? { body } : {query:{offset,prefix}}, host.signal);
  }

  async function read(resource, retry) {
    for (const delay of retry ? [0, 350, 900, 1800] : [0]) {
      if (delay) await new Promise((resolve) => setTimeout(resolve, delay));
      if (host.signal.aborted) return;
      try {
        return await call(resource);
      } catch (error) {
        const transient = !error.status || [404, 500, 502, 503, 504].includes(error.status);
        if (!retry || !transient || error.code?.startsWith('spoolman-connect/') || delay === 1800) throw error;
      }
    }
  }

  function refresh() {
    if (pending) return pending;
    if (host.signal.aborted) return Promise.resolve();
    lastAttempt = Date.now();
    publish({loading: true});
    const retry = snapshot.connection !== 'ready';
    pending = Promise.allSettled([read('positions', retry), read('spools', retry), read('print-policy', false)]).then(([fleet, inventory, policy]) => {
      if (host.signal.aborted) return;
      const code = inventory.reason?.code;
      const connection = inventory.status === 'fulfilled' ? 'ready' :
        code === 'spoolman-connect/UNCONFIGURED' ? 'unconfigured' :
        code === 'spoolman-connect/INVALID_URL' ? 'invalid' : 'unavailable';
      publish({
        loading: false,
        rows: fleet.status === 'fulfilled' ? fleet.value : snapshot.rows,
        positionsError: fleet.status !== 'fulfilled',
        spools: connection === 'ready' ? inventory.value : connection === 'unavailable' ? snapshot.spools : [],
        connection,
        lastSync: connection === 'ready' && fleet.status === 'fulfilled' ? Date.now() : snapshot.lastSync,
        upstream: code === 'spoolman-connect/UPSTREAM',
        usageUnit: policy.status === 'fulfilled' ? (policy.value?.usage_unit === 'mm' ? 'mm' : 'g') : snapshot.usageUnit,
        statisticsMode: policy.status === 'fulfilled' ? (policy.value?.statistics_mode || '') : snapshot.statisticsMode,
      });
    }).finally(() => { pending = undefined; });
    return pending;
  }

  const positionVersion = ({device,tool,version}) => ({device,tool,version});

  function save(row, spool, resolve, book = false, print = '', source, retry = false) {
    const position = positionVersion(row);
    if (resolve) return writePosition('positions/pending/' + (retry ? 'retry' : 'acknowledge'), position);
    if (book) return writePosition('positions/bookings', {...position, spool_id:spool, print});
    return writePosition('positions/assignment', {...position, spool_id:spool, assignment_version:row.assignment_version, source});
  }

  function correct({row, job, section, spoolID}, target) {
    return writePosition('positions/corrections', {...positionVersion(row), job, section, from_spool_id:spoolID, spool_id:target});
  }

  async function writePosition(resource, body) {
    try {
      await call(resource, body);
      if (!host.signal.aborted) channel?.postMessage('changed');
      void refreshStatistics();
      if (snapshot.printerStatistics) void refreshPrinterStatistics();
    } finally {
      if (pending) await pending;
      await refresh();
    }
  }

  async function editSpool(spoolId, changes) {
    await call('spools', changes, spoolId);
    if (!host.signal.aborted) channel?.postMessage('changed');
    if (pending) await pending;
    await refresh();
  }

  async function clearAssignments(rows) {
    let failures = 0;
    for (const row of rows) {
      try {
        await call('positions/assignment', { device: row.device, tool: row.tool, spool_id: 0,
          version: row.version, assignment_version: row.assignment_version });
      } catch {
        failures++;
      }
    }
    if (pending) await pending;
    await refresh();
    return failures;
  }

  async function moduleResource() {
    const resources = await host.client.listResources({query: {kind: 'sink'}}, host.signal);
    const instances = resources.items.filter((item) => item.namespace === host.namespace);
    if (instances.length !== 1) throw new Error('Expected one installed instance for this extension');
    return instances[0];
  }

  async function preferences(change) {
    const operation = {id: change ? 'put-spoolman-preferences' : 'get-spoolman-preferences',
      method: change ? 'PUT' : 'GET', path: `/api/v1/modules/${host.namespace}/preferences`,
      response:'json', anonymous:false};
    if (change) operation.body = 'application/json';
    const result = await host.client.transport.call(operation, change ? {body:change} : {}, host.signal);
    if (change) {
      if (pending) await pending;
      await refresh();
    }
    return result;
  }

  async function moduleLog() {
    const {kind, name} = await moduleResource();
    const log = await host.client.getResourceLog({path: {kind, name}}, host.signal);
    return log.lines.map(({at, text}) => `${at} ${text}`).join('\n');
  }

  function resetStatistics() {
    return host.client.transport.call({
      id:'reset-spoolman-usage-statistics', method:'DELETE', path:`/api/v1/modules/${host.namespace}/usage-statistics`,
      response:'json', anonymous:false,
    }, {}, host.signal).then(async () => {
      await statisticsPending;
      await printerStatisticsPending;
      return Promise.all([refreshStatistics(), ...(snapshot.printerStatistics ? [refreshPrinterStatistics()] : [])]);
    });
  }

  function refreshStatistics() {
    statisticsPending ??= call('usage-statistics').then(
      (statistics) => publish({statistics, statisticsFailed: false}),
      () => publish({statisticsFailed: true}),
    ).finally(() => { statisticsPending = undefined; });
    return statisticsPending;
  }

  function refreshPrinterStatistics() {
    printerStatisticsPending ??= call('usage-statistics/by-printer').then(
      (printerStatistics) => publish({printerStatistics, printerStatisticsFailed: false}),
      () => publish({printerStatisticsFailed: true}),
    ).finally(() => { printerStatisticsPending = undefined; });
    return printerStatisticsPending;
  }

  function refreshDashboard() {
    return Promise.all([refresh(), refreshStatistics(), refreshVersion(),
      ...(snapshot.printerStatistics ? [refreshPrinterStatistics()] : [])]);
  }

  function refreshVersion() {
    if (versionPending || host.signal.aborted) return versionPending;
    versionPending = (async () => {
      const [document, outdated] = await Promise.allSettled([
        host.client.getModuleOpenapi({path:{namespace:host.namespace}}, host.signal),
        host.client.listModuleOutdated({}, host.signal),
      ]);
      if (host.signal.aborted) return;
      const own = outdated.status === 'fulfilled'
        ? outdated.value.items?.find((item) => item.namespace === host.namespace) : undefined;
      publish({
        installedVersion: own?.installed ||
          (document.status === 'fulfilled' ? document.value.info?.version : snapshot.installedVersion),
        updateVersion: own?.status === 'update-possible' ? own.allowed :
          own?.status === 'blocked' ? own.latest : undefined,
        updateStatus: own?.status || 'unknown',
      });
    })().catch(() => {
      if (!host.signal.aborted) publish({updateStatus:'unknown', updateVersion:undefined});
    }).finally(() => { versionPending = undefined; });
    return versionPending;
  }

  async function backup(action, body, query) {
    const operation = {id: `${action}-spoolman-backup`,
      method: action.startsWith('uploads/') ? 'PUT' : body ? 'POST' : 'GET',
      path: `/api/v1/modules/${host.namespace}/data-backup${action === 'export' ? '' : '/' + action}`,
      response:'json', anonymous:false};
    if (body) operation.body = 'application/json';
    const result = await host.client.transport.call(operation, body ? {body} : {query}, host.signal);
    if (action === 'restore') {
      await Promise.all([pending, statisticsPending]);
      await refreshDashboard();
    }
    return result;
  }

  async function downloadBackup(onProgress) {
    const {data, transfer, size} = await backup('export');
    if (data) return new Blob([Uint8Array.fromBase64(data)]);
    const parts = [];
    for (let offset = 0; offset < size;) {
      const part = await backup('downloads/' + encodeURIComponent(transfer),undefined,{offset});
      const bytes = Uint8Array.fromBase64(part.data);
      if (bytes.length !== Math.min(size - offset, backupChunkSize)) throw new Error('Incomplete backup transfer');
      parts.push(bytes);
      offset += bytes.length;
      onProgress?.(offset / size);
    }
    if (!parts.length) throw new Error('Empty backup transfer');
    return new Blob(parts);
  }

  async function uploadBackup(bytes, onProgress) {
    if (bytes.length <= backupChunkSize) return {data:bytes.toBase64()};
    const {transfer} = await backup('uploads', {size:bytes.length});
    for (let offset = 0; offset < bytes.length; offset += backupChunkSize) {
      const part = bytes.subarray(offset, offset + backupChunkSize);
      const {received} = await backup('uploads/' + encodeURIComponent(transfer), {offset, data:part.toBase64()});
      if (received !== offset + part.length) throw new Error('Incomplete backup upload');
      onProgress?.(received / bytes.length);
    }
    return {upload:transfer};
  }

  let eventTimer;
  function refreshSoon() {
    if (eventTimer || host.signal.aborted) return;
    eventTimer = setTimeout(async () => {
      await pending;
      eventTimer = undefined;
      if (!host.signal.aborted) await Promise.all([refresh(), refreshStatistics()]);
    }, 350);
  }

  // Local writes notify other browser tabs. The host stream also catches printer
  // state changes and gaps after reconnect; periodic reads cover external edits.
  const channel = typeof BroadcastChannel === 'function' && typeof window !== 'undefined'
    ? new BroadcastChannel(host.namespace + ':inventory-changes') : null;
  channel?.addEventListener('message', refreshSoon);
  if (typeof host.client.events === 'function') void (async () => {
    try {
      const types = ['com.prusa.connect.device.presence.changed',
        'com.prusa.connect.device.state.changed', 'com.prusa.connect.device.telemetry.sampled',
        'com.prusa.connect.stream.continuity.lost'];
      for await (const event of host.client.events({types, interval:10000, signal:host.signal})) {
        const telemetry = event.type === 'com.prusa.connect.device.telemetry.sampled';
        const justRefreshed = Date.now() - lastAttempt < 8000;
        if (!telemetry || (!justRefreshed && snapshot.rows.some((row) => row.printing))) refreshSoon();
      }
    } catch { /* The periodic refresh remains available. */ }
  })();
  globalThis.window?.addEventListener('online', refreshSoon, {signal:host.signal});
  void refresh();
  const timer = setInterval(refresh, 30000);
  host.signal.addEventListener('abort', () => { clearInterval(timer); clearTimeout(eventTimer); channel?.close(); }, {once:true});
  return {
    readJobIndex, personal,readFavorites,readPickerLayout,toggleFavorite, setPickerLayout, refresh, refreshDashboard, refreshStatistics, refreshPrinterStatistics, refreshVersion, save, correct, call, clearAssignments, editSpool, moduleLog, preferences, resetStatistics, backup, downloadBackup, uploadBackup,
    subscribe(listen) {
      listeners.add(listen);
      listen(snapshot);
      return () => listeners.delete(listen);
    },
  };
}
