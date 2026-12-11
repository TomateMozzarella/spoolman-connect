export function createInventory(host) {
  let snapshot = { rows: [], spools: [], loading: true, connection: '', positionsError: false, upstream: false, usageUnit: 'g', statisticsMode: '' };
  let pending;
  let statisticsPending;
  const listeners = new Set();

  function publish(change) {
    snapshot = { ...snapshot, ...change };
    for (const listen of listeners) listen(snapshot);
  }

  function call(resource, body, spoolId) {
    const operation = {
      id: spoolId ? 'edit-spoolman-spool' : body ? 'change-spoolman-position' : {
        spools: 'list-spoolman-spools', positions: 'list-spoolman-positions', 'print-policy': 'spoolman-print-policy',
        'inventory-policy': 'spoolman-inventory-policy',
        'usage-statistics': 'spoolman-usage-statistics',
      }[resource],
      method: spoolId ? 'PATCH' : body ? 'POST' : 'GET',
      path: `/api/v1/modules/${host.namespace}/${resource}${spoolId ? `/${spoolId}` : ''}`,
      response: 'json',
      anonymous: false,
    };
    if (body) operation.body = 'application/json';
    return host.client.transport.call(operation, body ? { body } : {}, host.signal);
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
        upstream: code === 'spoolman-connect/UPSTREAM',
        usageUnit: policy.status === 'fulfilled' ? (policy.value?.usage_unit === 'mm' ? 'mm' : 'g') : snapshot.usageUnit,
        statisticsMode: policy.status === 'fulfilled' ? (policy.value?.statistics_mode || '') : snapshot.statisticsMode,
      });
    }).finally(() => { pending = undefined; });
    return pending;
  }

  async function save(row, spool, resolve, book = false, print = '', source, retry = false) {
    try {
      await call('positions', { device: row.device, tool: row.tool, spool_id: spool, resolve, book, print,
        version: row.version, assignment_version: row.assignment_version, source, retry });
    } finally {
      if (pending) await pending;
      await refresh();
    }
  }

  async function editSpool(spoolId, changes) {
    await call('spools', changes, spoolId);
    if (pending) await pending;
    await refresh();
  }

  async function clearAssignments(rows) {
    let failures = 0;
    for (const row of rows) {
      try {
        await call('positions', { device: row.device, tool: row.tool, spool_id: 0, resolve: false,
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
      return refreshStatistics();
    });
  }

  function refreshStatistics() {
    statisticsPending ??= call('usage-statistics').then(
      (statistics) => publish({statistics, statisticsFailed: false}),
      () => publish({statisticsFailed: true}),
    ).finally(() => { statisticsPending = undefined; });
    return statisticsPending;
  }

  function refreshDashboard() {
    return Promise.all([refresh(), refreshStatistics()]);
  }

  async function backup(action, body) {
    const operation = {id: `${action}-spoolman-backup`,
      method: body ? 'POST' : 'GET',
      path: `/api/v1/modules/${host.namespace}/data-backup${body ? '/' + action : ''}`,
      response:'json', anonymous:false};
    if (body) operation.body = 'application/json';
    const result = await host.client.transport.call(operation, body ? {body} : {}, host.signal);
    if (action === 'restore') {
      await Promise.all([pending, statisticsPending]);
      await refreshDashboard();
    }
    return result;
  }

  void refresh();
  const timer = setInterval(refresh, 30000);
  host.signal.addEventListener('abort', () => clearInterval(timer), {once:true});
  return {
    refresh, refreshDashboard, refreshStatistics, save, call, clearAssignments, editSpool, moduleLog, preferences, resetStatistics, backup,
    subscribe(listen) {
      listeners.add(listen);
      listen(snapshot);
      return () => listeners.delete(listen);
    },
  };
}
