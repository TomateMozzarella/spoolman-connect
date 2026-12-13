import assert from 'node:assert/strict';
import { test } from 'node:test';
import { printWithSpoolman } from './print.js';

for (const [spool, enabled, accept, prompt, starts, secondTool] of [
  [0, false, false, 'tool 1 · preflightUnassigned', 0],
  [0, false, true, 'tool 1 · preflightUnassigned', 1],
  [5, true, false, 'tool 1 · #5', 0],
  [5, true, true, 'tool 1 · #5', 1],
  [5, false, false, '', 1],
  [5, false, false, 'tool 1 · #5\ntool 2 · preflightUnassigned', 0, { spool_id: 0 }],
  [5, false, false, 'tool 1 · #5\ntool 2 · #7 · preflightPending', 0, { spool_id: 7, pending_mm: 14 }],
]) {
  test(`spool=${spool}, confirmation=${enabled}, accept=${accept}, second tool=${JSON.stringify(secondTool)}`, async () => {
    const requests = [];
    const host = { t: (key) => key, client: { async printDeviceFile(request) {
      requests.push(request);
      return { command: { ok: true } };
    } } };
    const inventory = { async call(resource) {
      if (resource === 'print-policy') return { confirm: enabled };
      const rows = [{ device: 'a', tool: '0', spool_id: spool }, { device: 'b', tool: '0', spool_id: 6 }];
      if (secondTool) rows.push({ device: 'a', tool: '1', ...secondTool });
      return rows;
    } };
    let details;
    await printWithSpoolman(host, inventory, { deviceId: 'a', path: 'usb/example.bgcode' }, async (value) => {
      details = value;
      assert.equal(requests.length, 0);
      return accept;
    });
    assert.deepEqual(details, prompt ? {
      filename: 'example.bgcode',
      tools: [{ device: 'a', tool: '0', spool_id: spool },
        ...(secondTool ? [{ device: 'a', tool: '1', ...secondTool }] : [])],
    } : undefined);
    assert.equal(requests.length, starts);
    if (starts) assert.deepEqual(requests[0], { path: { device_id: 'a' }, body: { path: 'usb/example.bgcode' } });
  });
}

test('confirmation includes the assigned spool details and tolerates unavailable inventory', async () => {
  const spool = {id:58, filament:{name:'White', material:'PCTG', color_hex:'FFFFFF'}};
  for (const unavailable of [false, true]) {
    let starts = 0;
    const host = {t:(key) => key, client:{async printDeviceFile() {
      starts++;
      return {command:{ok:true}};
    }}};
    const inventory = {async call(resource) {
      if (resource === 'positions') return [{device:'a',tool:'0',spool_id:58}];
      if (resource === 'print-policy') return {confirm:true};
      if (unavailable) throw new Error('inventory offline');
      return [spool, {id:99,filament:{name:'Other spool'}}];
    }};
    await printWithSpoolman(host, inventory, {deviceId:'a',path:'usb/test.bgcode'}, async (details) => {
      assert.equal(details.tools[0].spool, unavailable ? undefined : spool);
      assert.equal(details.inventoryUnavailable, unavailable ? true : undefined);
      assert.equal(starts, 0);
      return true;
    });
    assert.equal(starts, 1);
  }
});
