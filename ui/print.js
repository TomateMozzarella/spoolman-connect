import { toolLabel } from './filament.js';

export async function printWithSpoolman(host, inventory, file, confirm) {
  if (!file) throw new Error(host.t('cannotCheckPrint'));
  const [rows, policy] = await Promise.all([inventory.call('positions'), inventory.call('print-policy')]);
  const tools = rows.filter((row) => row.device === file.deviceId && row.tool);
  const t = (key) => host.t(key);
  const needsReview = !tools.length || tools.some((row) => !row.spool_id || row.pending_mm > 0);
  const summary = tools.map((row) =>
    `${toolLabel(t, row.tool)} · ${row.spool_id ? `#${row.spool_id}` : t('preflightUnassigned')}` +
    (row.pending_mm > 0 ? ` · ${t('preflightPending')}` : ''));
  if ((needsReview || policy.confirm) && !confirm([
    file.path.split('/').at(-1),
    t('printerFileCheckLimit'),
    summary.length ? summary.join('\n') : t('confirmMissing'),
  ].join('\n\n'))) return;
  const result = await host.client.printDeviceFile({
    path: { device_id: file.deviceId },
    body: { path: file.path },
  }, host.signal);
  if (!result.command.ok) throw new Error(result.command.machine_reason || host.t('printRefused'));
}
