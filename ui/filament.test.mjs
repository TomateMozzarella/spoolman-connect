import assert from 'node:assert/strict';
import { test } from 'node:test';
import { checkFilament, filamentNeeds } from './filament.js';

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
