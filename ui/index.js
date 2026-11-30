import Page from './page.js';
import Preflight from './preflight.js';
import PrinterCard from './printer-card.js';
import { createInventory } from './inventory.js';
import { printWithSpoolman } from './print.js';
import { toast } from '@prusa/connect-ui/primitives';
import { parsePrinterFileRef } from '@prusa/connect-ui/slots';

export default function register(host) {
  const inventory = createInventory(host);
  const warned = new Set();
  const unsubscribe = inventory.subscribe(({ rows, loading, positionsError, connection }) => {
    if (loading || positionsError || connection !== 'ready') return;
    for (const [device, tools] of Map.groupBy(rows, (row) => row.device)) {
      if (tools.some((row) => row.printing)) {
        if (!warned.has(device) && !tools.some((row) => row.spool_id)) {
          toast.warning(`${tools[0].name || device}: ${host.t('printingWithoutSpool')}`);
          warned.add(device);
        }
      } else {
        warned.delete(device);
      }
    }
  });
  host.signal.addEventListener('abort', unsubscribe, { once: true });
  host.register.deviceFileAction('print-spoolman', (ref) =>
    printWithSpoolman(host, inventory, parsePrinterFileRef(ref), (message) => window.confirm(message)));
  host.register.printSection('filament-preflight', (anchor, props) => Preflight(anchor, {
    host, inventory, get fileRef() { return props.fileRef; },
  }));
  host.register.page('spools', (anchor) => Page(anchor, { host, inventory }));
  host.register.deviceCard('loaded-spools', (anchor, props) => PrinterCard(anchor, {
    host, inventory, get deviceId() { return props.deviceId; },
  }));
  host.register.deviceTab('spools', (anchor, props) => Page(anchor, {
    host, inventory,
    get deviceId() { return props.deviceId; },
  }));
}
