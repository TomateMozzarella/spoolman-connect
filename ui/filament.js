export function toolLabel(t, id) {
  const [head, ...slots] = id.split('.').map((number) => Number(number) + 1);
  return [`${t('tool')} ${head}`, ...slots.map((slot) => `${t('slot')} ${slot}`)].join(' · ');
}

export function filamentNeeds(print) {
  const filaments = print?.filaments ?? [];
  const needed = filaments.filter((item) => item.used === true ||
    (item.used !== false && (item.filament_g > 0 || item.filament_mm > 0)));
  return {
    needed,
    incomplete: needed.length === 0 || filaments.some((item) =>
      item.used == null && !(item.filament_g > 0 || item.filament_mm > 0)),
  };
}

export function checkFilament(needed, positions, spools) {
  const stock = new Map(spools.map((spool) => [spool.id, spool]));
  const results = needed.map((item) => {
    const position = positions.find((row) => row.gcode_tools?.includes(item.index));
    const spool = stock.get(position?.spool_id);
    const required = item.filament_g > 0 ? item.filament_g : null;
    return { item, position, spool, required };
  });
  const weightBySpool = new Map();
  for (const { spool, required } of results) {
    if (spool && required !== null) {
      weightBySpool.set(spool.id, (weightBySpool.get(spool.id) ?? 0) + required);
    }
  }
  return results.map((result) => {
    const { position, spool, required } = result;
    const available = spool?.remaining_weight ?? null;
    const total = spool ? weightBySpool.get(spool.id) ?? null : null;
    const status = !position ? 'preflightUnmapped' :
      position.pending_mm > 0 ? 'preflightPending' :
      !position.spool_id ? 'preflightUnassigned' :
      !spool ? 'preflightSpoolUnavailable' :
      total !== null && available !== null && total > available ? 'preflightShort' :
      required === null || available === null ? 'preflightUnknownWeight' : 'preflightEnough';
    return { ...result, available, total, status };
  });
}
