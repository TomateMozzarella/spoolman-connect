export async function printWithSpoolman(host, inventory, file, confirm) {
  if (!file) throw new Error(host.t('cannotCheckPrint'));
  const [rows, policy] = await Promise.all([inventory.call('positions'), inventory.call('print-policy')]);
  const tools = rows.filter((row) => row.device === file.deviceId && row.tool);
  const spools = tools.filter((row) => row.spool_id).map((row) => `#${row.spool_id}`);
  if ((!spools.length || policy.confirm) && !confirm([
    file.path.split('/').at(-1),
    spools.length ? `${host.t('confirmPrint')} ${spools.join(', ')}` : host.t('confirmMissing'),
  ].join('\n\n'))) return;
  const result = await host.client.printDeviceFile({
    path: { device_id: file.deviceId },
    body: { path: file.path },
  }, host.signal);
  if (!result.command.ok) throw new Error(result.command.machine_reason || host.t('printRefused'));
}

