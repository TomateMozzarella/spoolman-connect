export async function printWithSpoolman(host, inventory, file, confirm) {
  if (!file) throw new Error(host.t('cannotCheckPrint'));
  const [rows, policy] = await Promise.all([inventory.call('positions'), inventory.call('print-policy')]);
  const tools = rows.filter((row) => row.device === file.deviceId && row.tool);
  const needsReview = !tools.length || tools.some((row) => !row.spool_id || row.pending_mm > 0);
  if ((needsReview || policy.confirm) && !await confirm({ filename: file.path.split('/').at(-1), tools })) return;
  if (host.signal?.aborted) return;
  const result = await host.client.printDeviceFile({
    path: { device_id: file.deviceId },
    body: { path: file.path },
  }, host.signal);
  if (!result.command.ok) throw new Error(result.command.machine_reason || host.t('printRefused'));
}
