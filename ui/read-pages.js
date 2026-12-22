export function mergePosition(rows, seenHistory, fragment) {
  const key = JSON.stringify([fragment.device, fragment.tool]);
  const {history: entries, open_prints: prints, ...fields} = fragment;
  let position = rows.get(key);
  if (!position) {
    position = fields;
    rows.set(key, position);
  }
  if (entries?.length) {
    let seen = seenHistory.get(key);
    if (!seen) {
      seen = new Set();
      seenHistory.set(key, seen);
    }
    const history = position.history ??= [];
    for (const entry of entries) {
      const signature = JSON.stringify(entry);
      if (seen.has(signature)) continue;
      seen.add(signature);
      history.push(entry);
    }
  }
  if (prints) {
    position.open_prints = {...position.open_prints, ...prints};
  }
}

export function mergeUsage(total, printers, {id, name, date, usage}) {
  let days = total;
  if (id) {
    if (!printers.has(id)) printers.set(id, {id, name, days:{}});
    days = printers.get(id).days;
  }
  if (!date) return;
  const previous = days[date];
  days[date] = previous ? {
    total: usage.total,
    materials: {...previous.materials, ...usage.materials},
    colors: {...previous.colors, ...usage.colors},
  } : usage;
}

export async function collectReadPages(fetchPage, merge, result) {
  let offset = 0;
  let prefix;
  do {
    const page = await fetchPage(offset,prefix);
    if (offset === 0 && !Array.isArray(page?.items)) return page;
    if (!Array.isArray(page?.items)) throw new Error('Invalid read page');
    for (const item of page.items) merge(item);
    const next = page.next_offset;
    if (next === undefined) return result();
    if (!Number.isSafeInteger(next) || next <= offset) throw new Error('Invalid read page offset');
    offset = next;
    prefix = page.prefix;
  } while (true);
}
