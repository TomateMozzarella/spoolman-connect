<script>
  import { jobUsage } from './job-usage-data.js';
  import { filamentMass, toolLabel } from './filament.js';
  import SpoolIcon from './spool-icon.js';
  let {host, inventory, jobId, readJob, compact = false} = $props();
  const t = (key) => host.t(key);
  const number = new Intl.NumberFormat(undefined, {maximumFractionDigits:2});
  let data = $state.raw({spools:[], loading:true});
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
  const settled = $derived(lines.filter((entry) => entry.status !== 'needsReview' && entry.status !== 'toBook'));
  const unsettled = $derived(lines.length > settled.length);
  const tools = $derived([...Map.groupBy(lines, (entry) => entry.tool)]);
  const spools = $derived([...new Set(settled.map((entry) => entry.spoolID).filter(Boolean))]);

  function amount(entries) {
    const weights = data.usageUnit === 'mm' ? [] : entries.map((entry) =>
      entry.grams > 0 ? entry.grams : entry.status === 'needsReview' ? filamentMass(entry.mm, spool(entry.spoolID)?.filament) : 0);
    const grams = weights.length > 0 && weights.every((value) => value > 0);
    const value = grams ? weights.reduce((sum, weight) => sum + weight, 0) :
      entries.reduce((sum, entry) => sum + entry.mm, 0);
    return value > 0 && value < 0.01 ? ('< 0.01 ' + (grams ? 'g' : 'mm')) : number.format(value) + (grams ? ' g' : ' mm');
  }

  function spool(id) {
    return data.spools.find((item) => item.id === id);
  }

  function spoolName(id) {
    return spool(id)?.filament?.name || (id ? String(id) : t('unassigned'));
  }
</script>

{#if compact}
  <div class="job-cell">
    {#if settled.length}
      <strong>{amount(settled)}</strong>
      <div class="job-spools">
        {#each spools.slice(0,2) as id (id)}
          {@const filament = spool(id)?.filament}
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
      <div class="job-summary">
        <h3>{t('jobFilamentUsage')}</h3>
        {#if settled.length}<div><small>{t('jobRecordedTotal')}</small><strong>{amount(settled)}</strong></div>{/if}
      </div>
      <div class="job-tools">
        {#each tools as [tool, entries] (tool)}
          <section class="tool-group" aria-label={toolLabel(t, tool)}>
            <h4>{toolLabel(t, tool)}</h4>
            <ul>
              {#each entries as entry}
                {@const assigned = spool(entry.spoolID)}
                {@const open = entry.status === 'needsReview' || entry.status === 'toBook'}
                <li>
                  <div class="spool-identity">
                    {#if assigned}<SpoolIcon filament={assigned.filament} {t} />{/if}
                    <div class="spool-meta">
                      <strong>{spoolName(entry.spoolID)}</strong>
                      {#if assigned}<small>{assigned.id}{assigned.filament?.material ? ' · ' + assigned.filament.material : ''}</small>{/if}
                    </div>
                  </div>
                  <div class="tool-use">
                    <strong>{amount([entry])}</strong>
                    <span class="status" class:open>{t(open ? entry.status : 'booking_' + entry.status)}</span>
                  </div>
                </li>
              {/each}
            </ul>
          </section>
        {/each}
      </div>
    {/if}
  </section>
{/if}

<style>
  .job-cell { display:grid; gap:.2rem; text-align:start; min-width:6rem; max-width:13rem; }
  .job-cell > strong, .tool-use > strong, .job-summary strong { font-variant-numeric:tabular-nums; white-space:nowrap; }
  .job-spools, .job-spool { display:flex; gap:.35rem; align-items:center; min-width:0; }
  .job-spools { flex-wrap:wrap; }
  .job-spool small { white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
  small, p { opacity:.78; }
  .open-label { color:var(--warning-text,#edb871); }
  .job-details { display:grid; gap:.7rem; min-width:0; }
  h3, h4, p { margin:0; }
  .job-summary { display:flex; justify-content:space-between; align-items:center; flex-wrap:wrap; gap:.6rem 1rem;
    padding:.8rem 1rem; border:1px solid var(--border,#8884); border-radius:.65rem; background:var(--muted,#8881); }
  .job-summary > div { display:flex; align-items:baseline; gap:.55rem; }
  .job-summary strong { font-size:1.45rem; }
  .job-tools { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,21rem),1fr)); gap:.65rem; }
  .tool-group { min-width:0; border:1px solid var(--border,#8884); border-radius:.65rem; }
  .tool-group h4 { padding:.55rem .85rem; background:var(--muted,#8881); border-radius:.65rem .65rem 0 0;
    font-size:.85rem; }
  .tool-group ul { margin:0; padding:0; list-style:none; }
  .job-tools li { display:flex; flex-wrap:wrap; justify-content:space-between; gap:.45rem .9rem; align-items:center;
    padding:.75rem .85rem; border-top:1px solid var(--border,#8884); }
  .spool-identity { display:flex; align-items:center; gap:.55rem; min-width:0; }
  .spool-identity { --spool-icon-size:2rem; }
  .spool-meta, .tool-use { display:grid; gap:.18rem; min-width:0; }
  .spool-meta strong { overflow-wrap:anywhere; }
  .tool-use { justify-items:end; margin-inline-start:auto; }
  .status { background:var(--muted,#8882); border-radius:1rem; padding:.2rem .48rem; font-size:.75rem; }
  .status.open { color:var(--warning-text,#edb871); }
</style>
