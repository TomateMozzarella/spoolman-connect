import Page from './page.js';
import JobUsage from './job-usage.js';
import { createJobReader } from './job-usage-data.js';
import Preflight from './preflight.js';
import PrinterCard from './printer-card.js';
import PrintConfirmation from './print-confirmation.js';
import UsageStatistics from './usage-statistics.js';
import { mount, unmount } from 'svelte';
import { createInventory } from './inventory.js';
import { printWithSpoolman } from './print.js';
import { toast } from '@prusa/connect-ui/primitives';
import { parsePrinterFileRef } from '@prusa/connect-ui/slots';

export default function register(host) {
  const inventory = createInventory(host);
  const readJob = createJobReader(host);
  host.register.jobColumn?.('job-filament', (anchor, props) => JobUsage(anchor, {
    host, inventory, readJob, compact: true, get jobId() { return props.jobId; },
  }));
  host.register.jobSection?.('job-filament', (anchor, props) => JobUsage(anchor, {
    host, inventory, readJob, get jobId() { return props.jobId; },
  }));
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
  let startingPrint = false;
  host.register.deviceFileAction('print-spoolman', async (ref) => {
    if (startingPrint || host.signal.aborted) return;
    startingPrint = true;
    try {
      await printWithSpoolman(host, inventory, parsePrinterFileRef(ref), (details) => showPrintConfirmation(host, inventory, details));
    } finally {
      startingPrint = false;
    }
  });
  host.register.printSection('filament-preflight', (anchor, props) => Preflight(anchor, {
    host, inventory, get fileRef() { return props.fileRef; },
  }));
  host.register.page('spools', (anchor) => Page(anchor, { host, inventory }));
  host.register.card('filament-usage', (anchor) => UsageStatistics(anchor, {host, inventory, variant: 'compact'}));
  host.register.card('filament-week-total', (anchor) => UsageStatistics(anchor, {host, inventory, variant: 'total'}));
  host.register.card('filament-trend', (anchor) => UsageStatistics(anchor, {host, inventory, variant: 'trend'}));
  host.register.deviceCard('loaded-spools', (anchor, props) => PrinterCard(anchor, {
    host, inventory, get deviceId() { return props.deviceId; },
  }));
  host.register.deviceTab('spools', (anchor, props) => Page(anchor, {
    host, inventory,
    get deviceId() { return props.deviceId; },
  }));
}

async function showPrintConfirmation(host, inventory, details) {
  if (host.signal.aborted) return false;
  const previous = document.activeElement;
  let finish;
  const decision = new Promise((resolve) => { finish = resolve; });
  const abort = () => finish(false);
  host.signal.addEventListener('abort', abort, { once:true });
  let component;
  try {
    component = mount(PrintConfirmation, { target:document.body, props:{ host, inventory, details, finish } });
    return await decision;
  } finally {
    host.signal.removeEventListener('abort', abort);
    if (component) await unmount(component);
    if (previous?.isConnected && document.activeElement === document.body) previous.focus();
  }
}
