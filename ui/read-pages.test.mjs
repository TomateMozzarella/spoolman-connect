import { test } from 'node:test';
import assert from 'node:assert/strict';
import { collectReadPages, mergePosition } from './read-pages.js';

test('requests page zero explicitly and merges overlapping history only once per tool', async () => {
  const first = {job:'job', spool_id:3, at:'2026-12-15T12:00:00Z', state:'booked', mm:35};
  const adjustment = {...first, state:'assumed'};
  const rows = new Map();
  const seenHistory = new Map();
  const offsets = [];
  const result = await collectReadPages((offset) => {
    offsets.push(offset);
    return offset === 0
      ? {items:[{device:'printer', tool:'0', history:[first]}], next_offset:1}
      : {items:[
        {device:'printer', tool:'0', history:[{...first}, adjustment], open_prints:{pending:{mm:10}}},
        {device:'printer', tool:'1', history:[{...first}]},
      ]};
  }, (fragment) => mergePosition(rows, seenHistory, fragment), () => [...rows.values()]);

  assert.deepEqual(offsets, [0, 1]);
  assert.deepEqual(result[0].history, [first, adjustment]);
  assert.deepEqual(result[0].open_prints, {pending:{mm:10}});
  assert.deepEqual(result[1].history, [first]);
});
