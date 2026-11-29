import assert from 'node:assert/strict';
import { test } from 'node:test';
import { printWithSpoolman } from './print.js';

for (const [spool, enabled, accept, prompt, starts] of [
  [0, false, false, 'confirmMissing', 0],
  [0, false, true, 'confirmMissing', 1],
  [5, true, false, 'confirmPrint #5', 0],
  [5, true, true, 'confirmPrint #5', 1],
  [5, false, false, '', 1],
]) {
  test(`spool=${spool}, confirmation=${enabled}, accept=${accept}`, async () => {
    const requests = [];
    const host = { t: (key) => key, client: { async printDeviceFile(request) {
      requests.push(request);
      return { command: { ok: true } };
    } } };
    const inventory = { async call(resource) {
      if (resource === 'print-policy') return { confirm: enabled };
      return [{ device: 'a', tool: '0', spool_id: spool }, { device: 'b', tool: '0', spool_id: 6 }];
    } };
    let message = '';
    await printWithSpoolman(host, inventory, { deviceId: 'a', path: 'usb/example.bgcode' }, (text) => {
      message = text;
      return accept;
    });
    assert.equal(message, prompt ? `example.bgcode\n\n${prompt}` : '');
    assert.equal(requests.length, starts);
    if (starts) assert.deepEqual(requests[0], { path: { device_id: 'a' }, body: { path: 'usb/example.bgcode' } });
  });
}

