import {filamentMass, matchesSpool} from './filament.js';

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

function parseJobKey(key) {
  const slash = key.lastIndexOf('/');
  if (slash < 1) return;
  let machineID = key.slice(0, slash);
  if (machineID.startsWith('"')) {
    try { machineID = JSON.parse(machineID); } catch { return; }
  }
  const timestamp = key.slice(slash + 1);
  if (!/^\d+$/.test(timestamp)) return;
  const started = Number(timestamp) / 1e6;
  if (!Number.isFinite(started) || started <= 0) return;
  return {machineID, started};
}

export function indexJobUsage(rows) {
  const index = new Map();
  function add(row, entry, status, spoolID, print) {
    if (!entry?.job || !(entry.mm > 0)) return;
    const parsed = parseJobKey(entry.job);
    if (!parsed) return;
    const key = JSON.stringify([row.device, parsed.machineID]);
    const records = index.get(key) ?? [];
    records.push({row, job:entry.job, started:parsed.started, name:entry.name, bookedAt:Date.parse(entry.at),
      tool:row.tool, section:entry.section ?? 0, spoolID, status, print, mm:entry.mm, grams:entry.grams});
    index.set(key, records);
  }
  for (const row of rows) {
    for (const entry of row.history ?? []) add(row, entry, entry.state, entry.spool_id);
    for (const [print, entry] of Object.entries(row.open_prints ?? {})) add(row, entry, 'toBook', 0, print);
    for (const entry of row.measured ?? []) add(row, entry, 'jobWaiting', entry.spool_id);
    if (row.pending_mm > 0 && !row.pending_correction) {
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
  const names = [job.display_name, job.path?.split('/').at(-1)].filter(Boolean);
  return groupUsage(records.filter((record) => {
    // Connect can take up to two seconds to write a new job. Only allow the
    // early window when the name agrees. Only settled bookings have a debit timestamp.
    const open = record.status === 'toBook' || record.status === 'needsReview' || record.status === 'jobWaiting';
    const early = record.started >= start - 2000 && names.includes(record.name) &&
      (open || record.bookedAt >= start);
    return (record.started >= start || early) && record.started < end;
  }));
}

// Booking history already has the exact print key. Look up all of its
// sections even when the current filter hides a pending or open amount.
export function printUsage(index, device, job) {
  const parsed = parseJobKey(job);
  if (!parsed) return [];
  const records = index.get(JSON.stringify([device, parsed.machineID])) ?? [];
  return groupUsage(records.filter((record) => record.job === job));
}

function groupUsage(records) {
  const groups = new Map();
  for (const record of records) {
    // Corrections always move the full amount, including any part of
    // the same booking that was previously reviewed by hand.
    const status = record.section && record.status === 'reviewed' ? 'confirmed' : record.status;
    // Keep original keys for editable sections and open amounts. Older
    // unsectioned records still aggregate across the host print interval.
    const key = JSON.stringify([record.section && record.job, record.section, record.tool, record.spoolID, status, record.print]);
    const totals = groups.get(key) ?? {...record, mm:0, grams:0};
    if (record.status === 'reviewed') totals.status = 'reviewed';
    totals.mm += record.mm;
    totals.grams = totals.grams != null && record.grams > 0 ? totals.grams + record.grams : null;
    groups.set(key, totals);
  }
  return [...groups.values()].sort((a,b) => a.tool.localeCompare(b.tool, undefined, {numeric:true}) ||
    a.section - b.section || a.spoolID - b.spoolID || a.status.localeCompare(b.status));
}

export function sectionRows(lines, outside = false) {
  return [...Map.groupBy(lines, (entry) => outside ? Date.parse(entry.at) || 0 : entry.section)]
    .sort(([a], [b]) => a - b)
    .map(([number, entries]) => ({number, entries, cells:Map.groupBy(entries, (entry) => entry.tool)}));
}

export function isBooked(entry) {
  return ['confirmed','reviewed','assumed'].includes(entry.status);
}

const number = new Intl.NumberFormat(undefined, {maximumFractionDigits:2});

export function usageAmount(entries, unit, stock) {
  if (!entries.length) return '—';
  const weights = unit === 'mm' ? [] : entries.map((entry) =>
    entry.grams > 0 ? entry.grams : entry.status === 'needsReview' ?
      filamentMass(entry.mm, stock.get(entry.spoolID)?.filament) : 0);
  const grams = weights.length > 0 && weights.every((value) => value > 0);
  const value = grams ? weights.reduce((sum, weight) => sum + weight, 0) :
    entries.reduce((sum, entry) => sum + entry.mm, 0);
  return (value > 0 && value < 0.01 ? '< 0.01' : number.format(value)) + (grams ? ' g' : ' mm');
}

export function canCorrectSection(lines, entry) {
  const {row, job, section, spoolID, status} = entry;
  if (!section || !spoolID || !['confirmed','reviewed'].includes(status)) return false;
  const matches = (p) => p?.job === job && p.section === section;
  if (row.pending_mm > 0) return !!row.pending_correction && matches(row.pending_print);
  return !matches(row.active_section) && !lines.some((other) => other !== entry && other.row === row && matches(other));
}

export function correctionNotice(t, row) {
  const transfer = row.pending_correction;
  return t('correctionInterrupted').replace('{from}', '#' + transfer.from_spool_id).replace('{to}', '#' + transfer.spool_id);
}

// Booking history preserves individual booking outcomes. Match each row
// to the same whole section that Jobs would change, including open usage
// that might be hidden by the current history filter.
export function historyCorrection(lines, entry) {
  const line = lines.find((item) => item.row.device === entry.row.device && item.tool === entry.row.tool &&
    item.job === entry.job && item.section === entry.section && item.spoolID === entry.spool_id);
  return line && canCorrectSection(lines, line) ? line : undefined;
}

// Keep one picker for a whole correction, including any reviewed portion.
// Other outcomes remain individually visible, with their original details.
export function historyLines(entries, jobLines) {
  const lines = [];
  const corrections = new Map();
  for (const entry of entries) {
    const correction = entry.state && historyCorrection(jobLines, entry);
    if (correction) {
      if (!corrections.has(correction)) {
        const line = {...correction, correction, outcomes:[]};
        corrections.set(correction, line);
        lines.push(line);
      }
      corrections.get(correction).outcomes.push(entry);
    } else {
      lines.push({...entry, tool:entry.row.tool, section:entry.section ?? 0, spoolID:entry.spool_id,
        outcomes:entry.state ? [entry] : []});
    }
  }
  return lines.sort((a,b) => a.tool.localeCompare(b.tool, undefined, {numeric:true}));
}

export function correctionOptions(spools) {
  return spools.filter((spool) => !spool.archived)
    .map((spool) => ({value:spool.id, label:spool.filament.name + ' #' + spool.id, detail:spool.filament.material}))
    .sort((a,b) => a.label.localeCompare(b.label, undefined, {numeric:true}));
}

export function spoolFilter(t, stock) {
  return {
    label:t('search'), placeholder:t('spoolSearchHint'), empty:t('preflightNoSpoolMatches'),
    matches:(option, query) => {
      const spool = stock.get(option.value);
      return spool && matchesSpool(spool, query, '');
    },
  };
}

export function correctionError(error) {
  return error.code === 'spoolman-connect/CREDIT_UNAVAILABLE' ? 'creditUnavailable' :
    error.code === 'spoolman-connect/TARGET_UNAVAILABLE' ? 'targetUnavailable' :
    error.status === 403 ? 'noPermission' : error.status === 409 ? 'assignmentChanged' : 'writeError';
}
