const outsidePrintGap = 3 * 60 * 1000;

export function bookedUsageGroups(entries) {
  const jobs = new Map();
  const sessions = new Map();
  const groups = [];
  for (const entry of entries) {
    if (entry.job) {
      const key = JSON.stringify([entry.row.device, entry.job]);
      if (!jobs.has(key)) {
        const group = [];
        jobs.set(key, group);
        groups.push(group);
      }
      jobs.get(key).push(entry);
      sessions.delete(JSON.stringify([entry.row.device, entry.row.tool]));
      continue;
    }

    const place = JSON.stringify([entry.row.device, entry.row.tool]);
    const identity = JSON.stringify([entry.spool_id, entry.state, !!entry.retried, entry.reason || '']);
    const previous = sessions.get(place);
    const at = Date.parse(entry.at);
    const gap = previous ? previous.at - at : Infinity;
    if (entry.spool_id > 0 && previous?.identity === identity && gap >= 0 && gap <= outsidePrintGap) {
      previous.entries.push(entry);
      previous.at = at;
    } else {
      const group = [entry];
      sessions.set(place, {entries:group, identity, at});
      groups.push(group);
    }
  }
  return groups;
}

// A print can have booked usage on one tool and open usage on another.
// Keep the existing outside-print sessions separate, even on the same printer.
export function historyGroups(booked, unbooked, review, filter) {
  const groups = new Map();
  const transfers = new Set();
  function add(entry, status, session) {
    const {row, job} = entry;
    const pending = row.pending_correction && job && job === row.pending_print?.job &&
      entry.section === row.pending_print.section && status === 'recentBookings';
    if (pending) transfers.add(row);
    if (filter !== 'all' && filter !== status && !(pending && filter === 'needsReview')) return;
    const key = JSON.stringify([row.device, job || [row.tool, status, session]]);
    const group = groups.get(key) ?? {key, entries:[]};
    if (pending || status === 'needsReview') group.review = true;
    if (status === 'toBook') group.unbooked = true;
    group.entries.push({...entry, status:entry.state ?? status});
    groups.set(key, group);
  }
  for (const entries of booked) {
    const first = entries.at(-1);
    const session = [first.at, first.spool_id, first.state, first.retried, first.reason];
    for (const entry of entries) add(entry, 'recentBookings', session);
  }
  for (const entries of unbooked) {
    for (const entry of entries) add(entry, 'toBook', entry.print);
  }
  for (const row of review) {
    // An interrupted transfer is already represented by its original booking.
    if (!transfers.has(row)) add({...row.pending_print, row, mm:row.pending_mm,
      spool_id:row.pending_spool_id || row.spool_id}, 'needsReview');
  }
  return [...groups.values()];
}
