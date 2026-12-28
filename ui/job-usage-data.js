// Host job UUIDs and the machine IDs in booking records are different.
export function createJobReader(host) {
  const pending = new Map();
  const queued = new Set();
  let active = 0;

  async function load(job) {
    active++;
    try {
      const result = await host.client.getJob({path:{job_id:job.id}}, job.controller.signal);
      for (const reader of job.readers) reader.resolve(result);
    } catch (error) {
      for (const reader of job.readers) reader.reject(error);
    } finally {
      if (pending.get(job.id) === job) pending.delete(job.id);
      active--;
      pump();
    }
  }

  function pump() {
    for (const job of queued) {
      if (active >= 4) break;
      queued.delete(job);
      void load(job);
    }
  }

  return (id, signal) => {
    const lifetime = signal ? AbortSignal.any([host.signal, signal]) : host.signal;
    if (lifetime.aborted) return Promise.reject(lifetime.reason);
    let job = pending.get(id);
    if (!job) {
      job = {id, controller:new AbortController(), readers:new Set()};
      pending.set(id, job);
      queued.add(job);
    }
    const result = new Promise((resolve, reject) => {
      function finish(callback, value) {
        lifetime.removeEventListener('abort', abort);
        job.readers.delete(reader);
        callback(value);
      }
      function abort() {
        finish(reject, lifetime.reason);
        if (!job.readers.size) {
          queued.delete(job);
          pending.delete(id);
          job.controller.abort(lifetime.reason);
        }
      }
      const reader = {resolve:value => finish(resolve, value), reject:error => finish(reject, error)};
      job.readers.add(reader);
      lifetime.addEventListener('abort', abort, {once:true});
    });
    pump();
    return result;
  };
}

export function indexJobUsage(rows) {
  const index = new Map();
  function add(row, entry, status, spoolID) {
    if (!entry?.job || !(entry.mm > 0)) return;
    const slash = entry.job.lastIndexOf('/');
    if (slash < 1) return;
    let machineID = entry.job.slice(0, slash);
    if (machineID.startsWith('"')) {
      try { machineID = JSON.parse(machineID); } catch { return; }
    }
    const timestamp = entry.job.slice(slash + 1);
    if (!/^\d+$/.test(timestamp)) return;
    const started = Number(timestamp) / 1e6;
    if (!Number.isFinite(started) || started <= 0) return;
    const key = JSON.stringify([row.device, machineID]);
    const records = index.get(key) ?? [];
    records.push({started, name:entry.name, bookedAt:Date.parse(entry.at), tool:row.tool, spoolID, status, mm:entry.mm, grams:entry.grams});
    index.set(key, records);
  }
  for (const row of rows) {
    for (const entry of row.history ?? []) add(row, entry, entry.state, entry.spool_id);
    for (const entry of Object.values(row.open_prints ?? {})) add(row, entry, 'toBook', 0);
    if (row.pending_mm > 0) {
      add(row, {...row.pending_print, mm:row.pending_mm}, 'needsReview', row.pending_spool_id || row.spool_id);
    }
  }
  return index;
}

export function jobUsage(index, job) {
  const start = Date.parse(job?.started);
  const end = job?.ended ? Date.parse(job.ended) : Infinity;
  if (!job?.device_id || !job.device_job_id || !Number.isFinite(start) || !(end > start)) return [];
  const records = index.get(JSON.stringify([job.device_id, job.device_job_id])) ?? [];
  const groups = new Map();
  const names = [job.display_name, job.path?.split('/').at(-1)].filter(Boolean);
  for (const record of records) {
    // Connect can take up to two seconds to write a new job. Only allow the
    // early window when the name agrees. Only settled bookings have a debit timestamp.
    const open = record.status === 'toBook' || record.status === 'needsReview';
    const early = record.started >= start - 2000 && names.includes(record.name) &&
      (open || record.bookedAt >= start);
    if ((record.started < start && !early) || record.started >= end) continue;
    const key = JSON.stringify([record.tool, record.spoolID, record.status]);
    const totals = groups.get(key) ?? {...record, mm:0, grams:0};
    totals.mm += record.mm;
    totals.grams = totals.grams != null && record.grams > 0 ? totals.grams + record.grams : null;
    groups.set(key, totals);
  }
  return [...groups.values()].sort((a,b) => a.tool.localeCompare(b.tool, undefined, {numeric:true}) ||
    a.spoolID - b.spoolID || a.status.localeCompare(b.status));
}
