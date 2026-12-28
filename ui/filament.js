export function toolLabel(t, id) {
  const [head, ...slots] = id.split('.').map((number) => Number(number) + 1);
  return [`${t('tool')} ${head}`, ...slots.map((slot) => `${t('slot')} ${slot}`)].join(' · ');
}

// The ID comes first so it survives truncation. It is all that is shown for a spool missing from the inventory.
export function spoolIdentity(spool, id = spool?.id) {
  const filament = spool?.filament;
  return [id, filament?.vendor?.name, filament?.name, filament?.material].filter(Boolean).join(' · ');
}

export function filamentMass(mm, profile) {
  const diameter = profile?.diameter;
  const density = profile?.density;
  if (!Number.isFinite(diameter) || diameter <= 0 || !Number.isFinite(density) || density <= 0) return 0;
  return Math.PI * (diameter / 2) ** 2 * density * mm / 1000;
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
    const expectedMaterial = material(result.item.material);
    const assignedMaterial = material(spool?.filament?.material);
    const materialMismatch = Boolean(expectedMaterial && assignedMaterial && expectedMaterial !== assignedMaterial);
    return { ...result, available, total, status, materialMismatch };
  });
}

function material(value) {
  return value?.trim().toLowerCase() || '';
}

export function hexColour(value) {
  const hex = typeof value === 'string' ? value.replace(/^#/, '') : '';
  return /^[\da-f]{6}$/i.test(hex) ? `#${hex.toLowerCase()}` : '';
}

function rgb(hex) {
  return hex.slice(1).match(/../g).map((part) => parseInt(part, 16));
}

export function colourGroup(value) {
  const hex = hexColour(value);
  if (!hex) return 'unknown';
  const [r, g, b] = rgb(hex).map((channel) => channel / 255);
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const spread = max - min;
  if (max < .16) return 'black';
  if (spread / max < .18) return min > .8 ? 'white' : 'gray';
  const hue = ((max === r ? (g-b)/spread : max === g ? 2+(b-r)/spread : 4+(r-g)/spread) * 60 + 360) % 360;
  if (hue >= 345 || hue < 16) return 'red';
  if (hue < 45) return max < .62 ? 'brown' : 'orange';
  if (hue < 72) return 'yellow';
  if (hue < 165) return 'green';
  if (hue < 255) return 'blue';
  if (hue < 295) return 'purple';
  return 'pink';
}

export function matchesSpool(spool, query, colourName) {
  const fields = [spool.id, spool.filament?.name, spool.filament?.material,
    hexColour(spool.filament?.color_hex), colourName].join(' ').toLowerCase();
  return query.toLowerCase().trim().split(/\s+/).every((part) => /^#\d+$/.test(part)
    ? part.slice(1) === String(spool.id)
    : fields.includes(part));
}

export function groupPreflightResults(results, materialWarning) {
  const review = [];
  const ready = [];
  for (const result of results) {
    const needsReview = result.status !== 'preflightEnough' || (materialWarning && result.materialMismatch);
    (needsReview ? review : ready).push(result);
  }
  return {review, ready};
}

export function prioritizeSpools(a, b, favorites, layout = defaultPickerLayout) {
  const fav = layout.favorites ? Number(favorites.includes(b.id)) - Number(favorites.includes(a.id)) : 0;
  const recent = layout.recent ? (Date.parse(b.last_used) || 0) - (Date.parse(a.last_used) || 0) : 0;
  return layout.first === 'recent' ? recent || fav : fav || recent;
}

export const defaultPickerLayout = Object.freeze({favorites:true, recent:true, first:'favorites'});

export function groupPickerSpools(spools, favorites, layout) {
  const {favorites:showFavorites, recent:showRecent, first} = layout ?? defaultPickerLayout;
  const ordered = first === 'recent' ? ['lastUsed', 'favorites'] : ['favorites', 'lastUsed'];
  const groups = new Map([...ordered, 'all'].map((label) => [label, []]));
  for (const spool of spools) {
    const label = ordered.find((key) => key === 'favorites'
      ? showFavorites && favorites.includes(spool.id)
      : showRecent && Number.isFinite(Date.parse(spool.last_used))) ?? 'all';
    groups.get(label).push(spool);
  }
  groups.get('lastUsed').sort((a,b) => Date.parse(b.last_used) - Date.parse(a.last_used));
  return [...groups].flatMap(([label, items]) => items.length ? [{label, items}] : []);
}

export function remainingFraction(spool) {
  if (!Number.isFinite(spool?.initial_weight) || spool.initial_weight <= 0 ||
      !Number.isFinite(spool.remaining_weight)) return null;
  return Math.min(1, Math.max(0, spool.remaining_weight / spool.initial_weight));
}

export function suggestSpools(result, results, spools, favorites = [], layout = defaultPickerLayout) {
  const expected = material(result.item.material);
  if (!result.position || result.position.pending_mm > 0 || !expected || result.required === null ||
      (result.status === 'preflightEnough' && !result.materialMismatch)) return [];
  const needed = results.filter((other) => other.position === result.position);
  if (needed.some((other) => other.required === null || material(other.item.material) !== expected)) return [];
  const toolWeight = needed.reduce((sum, other) => sum + other.required, 0);
  const colours = new Set(needed.map((other) => hexColour(other.item.colour)).filter(Boolean));
  const target = colours.size === 1 ? rgb([...colours][0]) : null;
  return spools.flatMap((spool) => {
    if (spool.archived || spool.id === result.spool?.id || material(spool.filament?.material) !== expected ||
        !Number.isFinite(spool.remaining_weight)) return [];
    const otherUses = results.filter((other) => other.position !== result.position && other.spool?.id === spool.id);
    if (otherUses.some((other) => other.required === null)) return [];
    const margin = spool.remaining_weight - toolWeight - otherUses.reduce((sum, other) => sum + other.required, 0);
    if (margin < 0) return [];
    const hex = hexColour(spool.filament?.color_hex);
    const distance = target && hex
      ? rgb(hex).reduce((sum, channel, index) => sum + (channel - target[index]) ** 2, 0)
      : target ? Infinity : 0;
    return [{spool, margin, distance}];
  }).sort((a, b) => (a.distance === b.distance ? 0 : a.distance - b.distance) ||
    prioritizeSpools(a.spool, b.spool, favorites, layout) || a.margin - b.margin || a.spool.id - b.spool.id)
    .slice(0, 3).map(({spool}) => spool);
}
