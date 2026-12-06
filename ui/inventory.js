export function createInventory(host) {
  let snapshot = { rows: [], spools: [], loading: true, connection: '', positionsError: false, upstream: false };
  let pending;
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
    pending = Promise.allSettled([read('positions', retry), read('spools', retry)]).then(([fleet, inventory]) => {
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
      });
    }).finally(() => { pending = undefined; });
    return pending;
  }

  async function save(row, spool, resolve, book = false, print = '', source) {
    try {
      await call('positions', { device: row.device, tool: row.tool, spool_id: spool, resolve, book, print,
        version: row.version, assignment_version: row.assignment_version, source });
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

  void refresh();
  const timer = setInterval(refresh, 30000);
  host.signal.addEventListener('abort', () => clearInterval(timer), {once:true});
  return {
    refresh, save, call, clearAssignments, editSpool,
    subscribe(listen) {
      listeners.add(listen);
      listen(snapshot);
      return () => listeners.delete(listen);
    },
  };
}
