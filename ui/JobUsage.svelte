<script>
  import UsageTable from './usage-table.js';
  import { jobUsage, isBooked, correctionOptions, usageAmount } from './job-usage-data.js';
  import SpoolIcon from './spool-icon.js';

  let {host, inventory, jobId, readJob, compact = false} = $props();
  const t = (key) => host.t(key);
  let data = $state.raw({rows:[], spools:[], loading:true});
  let job = $state();
  let failed = $state(false);
  $effect(() => inventory.subscribe((snapshot) => { data = snapshot; }));
  $effect(() => {
    const id = jobId;
    const request = new AbortController();
    job = undefined;
    failed = false;
    if (id) void readJob(id, request.signal).then(
      (result) => { if (!request.signal.aborted) job = result; },
      () => { if (!request.signal.aborted && !host.signal.aborted) failed = true; },
    );
    return () => request.abort();
  });
  const lines = $derived(data.positionsError || !job ? [] : jobUsage(inventory.readJobIndex(data.rows), job));
  const settled = $derived(lines.filter(isBooked));
  const unsettled = $derived(lines.length > settled.length || lines.some(({row, job}) =>
    row.pending_correction && row.pending_print?.job === job));
  const spools = $derived([...new Set(settled.map((entry) => entry.spoolID).filter(Boolean))]);
  const options = $derived(correctionOptions(data.spools));
  const stock = $derived(new Map(data.spools.map((spool) => [spool.id, spool])));
</script>

{#if compact}
  <div class="job-cell">
    {#if settled.length}
      <strong>{usageAmount(settled, data.usageUnit, stock)}</strong>
      <div class="job-spools">
        {#each spools.slice(0,2) as id (id)}
          {@const filament = stock.get(id)?.filament}
          <span class="job-spool">
            {#if filament}<SpoolIcon {filament} {t} /><small aria-hidden="true">·</small>{/if}
            <small>{filament?.material || String(id)}</small>
          </span>
        {/each}
        {#if spools.length > 2}<small>+{spools.length - 2}</small>{/if}
      </div>
    {/if}
    {#if unsettled}<small class="open-label">{t('jobOpenUsage')}</small>{/if}
    {#if !lines.length}<span title={t(failed || data.positionsError ? 'jobUsageUnavailable' : 'jobNoUsage')}>—</span>{/if}
  </div>
{:else}
  <section class="job-details" aria-label={t('jobFilamentUsage')}>
    {#if failed || data.positionsError}
      <p>{t('jobUsageUnavailable')}</p>
    {:else if !job || data.loading && !lines.length}
      <p role="status">{t('loading')}</p>
    {:else if !lines.length}
      <p>{t('jobNoUsage')}</p>
    {:else}
      <UsageTable {t} {inventory} jobLines={lines} unit={data.usageUnit} {stock} {options} ready={data.connection === 'ready'} />
    {/if}
  </section>
{/if}

<style>
  .job-cell { display:grid; gap:.2rem; text-align:start; min-width:6rem; max-width:13rem; }
  .job-cell > strong { font-variant-numeric:tabular-nums; white-space:nowrap; }
  .job-spools, .job-spool { display:flex; align-items:center; gap:.35rem; min-width:0; }
  .job-spools { flex-wrap:wrap; }
  .job-spool small { white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
  small, p { opacity:.78; }
  .open-label { color:var(--warning-text,#edb871); }
  .job-details { min-width:0; }
  p { margin:0; }
</style>
