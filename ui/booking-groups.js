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
