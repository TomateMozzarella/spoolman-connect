import assert from 'node:assert/strict';
import { test } from 'node:test';
import { checkFilament, colourGroup, filamentNeeds, groupPreflightResults, groupPickerSpools, matchesSpool, prioritizeSpools, remainingFraction, spoolIdentity, suggestSpools } from './filament.js';

test('uses only reported filaments and preserves unknown requirements', () => {
  const items = [
    { index: 0, used: false, filament_g: 100 },
    { index: 2, filament_g: 120 },
    { index: 3, used: true },
    { index: 4 },
  ];
  assert.deepEqual(filamentNeeds({ filaments: items }), {
    needed: [items[1], items[2]], incomplete: true,
  });
  assert.deepEqual(filamentNeeds(), { needed: [], incomplete: true });
});

test('uses the G-code mapping and checks the combined demand on a shared spool', () => {
  const results = checkFilament(
    [{index: 1, filament_g: 55}, {index: 3, filament_g: 40}, {index: 5, filament_g: 5}, {index: 9, filament_g: 5}],
    [{tool: '0.4', gcode_tools: [1, 3], spool_id: 7}, {tool: '0.5', gcode_tools: [5], spool_id: 0}],
    [{id: 7, remaining_weight: 85}],
  );
  assert.deepEqual(results.map((result) => result.status),
    ['preflightShort', 'preflightShort', 'preflightUnassigned', 'preflightUnmapped']);
  assert.equal(results[0].total, 95);
});

test('distinguishes sufficient, unknown, unlisted and unresolved rolls', () => {
  const items = [0, 1, 2, 3].map((index) => ({index, filament_g: 10}));
  const positions = items.map(({index}) => ({gcode_tools: [index], spool_id: index + 1, pending_mm: index === 3 ? 3 : 0}));
  const stock = [{id: 1, remaining_weight: 10}, {id: 2}, {id: 4, remaining_weight: 30}];
  assert.deepEqual(checkFilament(items, positions, stock).map((result) => result.status),
    ['preflightEnough', 'preflightUnknownWeight', 'preflightSpoolUnavailable', 'preflightPending']);
});

test('flags a material mismatch and accounts for other uses of a suggested spool', () => {
  const items = [
    {index: 0, material: ' PETG ', filament_g: 60},
    {index: 1, material: 'PETG', filament_g: 55},
  ];
  const positions = [{gcode_tools: [0], spool_id: 1}, {gcode_tools: [1], spool_id: 2}];
  const spools = [
    {id: 1, filament: {material:'PLA'}, remaining_weight: 200},
    {id: 2, filament: {material:'PETG'}, remaining_weight: 100},
    {id: 3, filament: {material:'PETG'}, remaining_weight: 59},
    {id: 4, filament: {material:'petg'}, remaining_weight: 65},
    {id: 5, filament: {material:'PETG'}, remaining_weight: 80, archived: true},
  ];
  const results = checkFilament(items, positions, spools);
  assert.equal(results[0].materialMismatch, true);
  assert.equal(results[1].materialMismatch, false);
  assert.deepEqual(suggestSpools(results[0], results, spools).map((spool) => spool.id), [4]);
});

test('ranks exact and similar colors before weight, with weight fallback for missing color', () => {
  const positions = [{gcode_tools: [0], spool_id: 0}];
  const spools = [
    {id: 1, remaining_weight: 101, filament: {material:'PLA'}},
    {id: 2, remaining_weight: 110, filament: {material:'PLA', color_hex:'FF0000'}},
    {id: 3, remaining_weight: 135, filament: {material:'PLA', color_hex:'467965'}},
    {id: 4, remaining_weight: 120, filament: {material:'PLA', color_hex:'497A69'}},
    {id: 5, remaining_weight: 99, filament: {material:'PLA', color_hex:'467965'}},
  ];
  for (const [colour, expected] of [['#467965', [3, 4, 2]], [undefined, [1, 2, 4]]]) {
    const results = checkFilament([{index:0, material:'PLA', filament_g:100, colour}], positions, spools);
    assert.deepEqual(suggestSpools(results[0], results, spools).map((spool) => spool.id), expected);
  }
});

test('search finds localized colors, names and spool IDs', () => {
  const spool = {id:32, filament:{name:'Wald', material:'PLA', color_hex:'497A69'}};
  assert.equal(colourGroup(spool.filament.color_hex), 'green');
  for (const query of ['GRÜN', 'wald', '#32', '32 grün', '#497a69']) {
    assert.equal(matchesSpool(spool, query, 'Grün'), true, query);
  }
  assert.equal(matchesSpool(spool, 'blau', 'Grün'), false);
  assert.equal(matchesSpool(spool, '#3', 'Grün'), false);
});

test('groups review items ahead of the passing tools on an eight-tool print', () => {
  const ready = Array.from({length: 5}, () => ({status:'preflightEnough'}));
  const shortage = {status:'preflightShort'};
  const mismatch = {status:'preflightEnough', materialMismatch:true};
  const missing = {status:'preflightUnassigned'};
  const tools = [ready[0], shortage, ...ready.slice(1), mismatch, missing];
  assert.deepEqual(groupPreflightResults(tools, true), {review:[shortage, mismatch, missing], ready});
  assert.deepEqual(groupPreflightResults(tools, false), {review:[shortage, missing], ready:[...ready, mismatch]});
});

test('favorite rolls lead manual selection and recent use breaks ties', () => {
  const unknown = {id: 1};
  const recentlyUsed = {id: 2, last_used: '2026-12-10T12:00:00Z'};
  const favorite = {id: 3, last_used: '2026-12-01T12:00:00Z'};
  assert.deepEqual([unknown, recentlyUsed, favorite].sort((a,b) => prioritizeSpools(a,b,[3])).map((spool) => spool.id), [3,2,1]);
});

test('a remaining weight with unknown capacity never produces a misleading fill level', () => {
  assert.equal(remainingFraction({remaining_weight: 250}), null);
  assert.equal(remainingFraction({remaining_weight: 0, initial_weight: 1000}), 0);
  assert.equal(remainingFraction({remaining_weight: 125, initial_weight: 250}), .5);
  assert.equal(remainingFraction({remaining_weight: 501, initial_weight: 500}), 1);
});
test('picker layout orders groups, avoids duplicates and preserves spools when groups are hidden', () => {
  const ordinary = {id: 1};
  const recentlyUsed = {id: 2, last_used: '2026-12-10T12:00:00Z'};
  const favoriteAndRecent = {id: 3, last_used: '2026-12-11T12:00:00Z'};
  const favorite = {id: 4};
  const stock = [ordinary, recentlyUsed, favoriteAndRecent, favorite];
  const favorites = [3,4];
  const groups = (layout) => groupPickerSpools(stock, favorites, layout)
    .map(({label, items}) => [label, items.map((spool) => spool.id)]);
  assert.deepEqual(groups(undefined), [['favorites',[3,4]], ['lastUsed',[2]], ['all',[1]]]);
  assert.deepEqual(groups({favorites:true, recent:true, first:'recent'}), [['lastUsed',[3,2]], ['favorites',[4]], ['all',[1]]]);
  assert.deepEqual(groups({favorites:false, recent:false, first:'recent'}), [['all',[1,2,3,4]]]);
});

test('spool identity leads with the unprefixed ID and omits unavailable details', () => {
  const spool = {id: 12, filament: {name: 'Black', material: 'PLA', vendor: {name: 'Tangled'}}};
  assert.equal(spoolIdentity(spool), '12 · Tangled · Black · PLA');
  assert.equal(spoolIdentity({id: 12, filament: {name: 'Black'}}), '12 · Black');
  assert.equal(spoolIdentity({id: 12, filament: {}}), '12');
  assert.equal(spoolIdentity(undefined, 12), '12');
});
