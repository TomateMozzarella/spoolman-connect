<script>
  import SelectMenu from './select-menu.js';
  import SpoolIcon from './spool-icon.js';
  import { toolLabel } from './filament.js';
  import { canCorrectSection, correctionError, correctionNotice, historyLines, isBooked,
    sectionRows, spoolFilter, usageAmount } from './job-usage-data.js';

  let { t, inventory, jobLines, entries, unit, stock, options, ready, saving = $bindable(false),
    ondetails, onreview, pendingReasons } = $props();
  const lines = $derived(entries ? historyLines(entries, jobLines) : jobLines);
  const outside = $derived(entries && !entries[0].job && !!entries[0].at);
  const sections = $derived(sectionRows(lines, outside));
  const tools = $derived([...Map.groupBy(lines, (line) => line.tool)]);
  const booked = $derived(lines.filter(isBooked));
  const totalLabel = $derived(t(booked.length === lines.length ? 'usageTotal' : 'bookedFilter'));
  const toolTotals = $derived(sections.length > 1 && booked.length > 0);
  const filter = $derived(spoolFilter(t, stock));
  const time = new Intl.DateTimeFormat(undefined, {timeStyle:'medium'});
  const amount = (items) => usageAmount(items, unit, stock);
  let failed = $state.raw();

  async function saveUsage(entry, target) {
    if (saving) return;
    saving = true;
    failed = undefined;
    try {
      if (entry.status === 'toBook') {
        await inventory.save(entry.row, target, false, true, entry.print);
      } else if (target) {
        await inventory.correct(entry, target);
      } else {
        await inventory.save(entry.row, 0, true);
      }
    } catch (error) {
      const message = error.code === 'spoolman-connect/BOOKING_REVIEW' ? 'bookingReview' : correctionError(error);
      failed = {job:entry.job, tool:entry.tool, section:entry.section, print:entry.print, target, message};
    } finally {
      saving = false;
    }
  }
</script>

<div class="grid-scroll">
  <table aria-label={t('jobFilamentUsage')}>
    <thead><tr>
      <th scope="col">{t('tool')}</th>
      {#each sections as section}
        <th scope="col">
          {#if outside}
            {section.number ? time.format(section.number) : t('bookingTimeUnknown')}
          {:else if section.number}
            {t('jobSection')} {section.number}
          {:else}
            {t(sections.length > 1 ? 'jobAggregate' : 'historyConsumption')}
          {/if}
        </th>
      {/each}
      {#if toolTotals}<th scope="col" class="sum">{totalLabel}</th>{/if}
    </tr></thead>
    <tbody>
      {#each tools as [tool, items] (tool)}
        <tr>
          <th scope="row">{toolLabel(t, tool)}</th>
          {#each sections as section (section.number)}
            <td>
              {#each section.cells.get(tool) ?? [] as line}
                {@render usage(line)}
              {:else}
                <div class="cell"><span class="empty">{t('noRecordedUsage')}</span></div>
              {/each}
            </td>
          {/each}
          {#if toolTotals}<td class="sum"><strong>{amount(items.filter(isBooked))}</strong></td>{/if}
        </tr>
      {/each}
    </tbody>
    {#if booked.length && tools.length > 1}
      <tfoot><tr>
        <th scope="row">{totalLabel}</th>
        {#each sections as section}
          <td><strong>{amount(section.entries.filter(isBooked))}</strong></td>
        {/each}
        {#if toolTotals}<td class="sum"><strong>{amount(booked)}</strong></td>{/if}
      </tr></tfoot>
    {/if}
  </table>
</div>

{#snippet usage(line)}
  {@const open = line.status === 'toBook'}
  {@const key = open ? JSON.stringify([line.row.device, line.tool, line.print, line.row.version]) : line.spoolID}
  {@const disabled = saving || !ready || (open && (line.row.pending_mm > 0 || line.print == null))}
  {@const spool = stock.get(line.spoolID)}
  {@const label = toolLabel(t, line.tool) + (line.section ? ' · ' + t('jobSection') + ' ' + line.section : '')}
  {@const correction = entries ? line.correction : canCorrectSection(jobLines, line) && line}
  {@const interrupted = line.row.pending_correction && (correction || line.status === 'needsReview')}
  {@const name = spool ? spool.filament.name + ' #' + spool.id : line.spoolID ? '#' + line.spoolID : t('unassigned')}
  <div class="cell">
    {#if spool && ondetails}
      <button type="button" class="spool" aria-label={t('filamentDetails') + ' · ' + name}
        title={t('filamentDetails')} aria-haspopup="dialog" onclick={() => ondetails(spool)}>
        <SpoolIcon filament={spool.filament} {t} />
      </button>
    {:else if spool}
      <span class="spool"><SpoolIcon filament={spool.filament} {t} /></span>
    {/if}
    <div class="choice">
      {#if open || (correction && !interrupted)}
        {#key key}
          <SelectMenu compact wrap controlled label={t(open ? 'chooseSpool' : 'spool') + ' · ' + label}
            {options} {filter} value={line.spoolID} placeholder={open ? t('chooseSpool') : name} {disabled}
            onchange={(id) => saveUsage(open ? line : correction, id)} />
        {/key}
      {:else}
        <div class="spool-name">{name}</div>
      {/if}
    </div>
    <div class="detail">
      {#if spool?.filament.material}<span class="material">{spool.filament.material}</span>{/if}
      {#if !open && !isBooked(line) && !interrupted}<small class="warning">{t(line.status)}</small>{/if}
      <span class="value">{amount([line])}</span>
    </div>
    {#if interrupted}
      <div class="notice warning">
        <span role="alert">{correctionNotice(t, line.row)}</span>
        <button type="button" disabled={saving} onclick={() => saveUsage(line)}>{t('weightsCorrected')}</button>
      </div>
    {:else if line.status === 'needsReview' && onreview}
      <button type="button" class="notice" disabled={saving} onclick={() => onreview(line.row)}>
        {t(line.row.pending_reason === 'offline' ? 'pendingWaiting' : 'reconcile')}
      </button>
    {:else if entries}
      {#each line.outcomes as outcome}
        {#if outcome.state !== 'confirmed' || outcome.retried || outcome.reason || line.outcomes.length > 1}
          <small class="notice">{t('booking_' + outcome.state)}
            {#if line.outcomes.length > 1} · {amount([outcome])}{/if}
            {#if outcome.retried} · {t('bookingRetried')}{/if}
            {#if outcome.reason} · {t(pendingReasons[outcome.reason] ?? 'pendingUnconfirmed')}{/if}
          </small>
        {/if}
      {/each}
    {:else if isBooked(line) && line.status !== 'confirmed'}
      <small class="notice">{t('booking_' + line.status)}</small>
    {/if}
    {#if failed && failed.job === line.job && failed.tool === line.tool && failed.section === line.section &&
        failed.print === line.print && !(failed.target && interrupted)}
      <small class="notice warning" role="alert">{t(failed.message)}</small>
    {/if}
  </div>
{/snippet}

<style>
  .grid-scroll { overflow-x:auto; border:1px solid var(--border,#8884); border-radius:.5rem; }
  table { width:100%; border-collapse:collapse; font-size:.88rem; font-variant-numeric:tabular-nums; color:inherit; }
  th, td { padding:.48rem .65rem; vertical-align:middle; text-align:start; }
  th { font-weight:600; }
  thead th { font-size:.84rem; background:var(--muted,#8881); }
  tbody tr, tfoot tr { border-top:1px solid var(--border,#8883); }
  tbody th, .cell { font-weight:400; }
  th[scope=row] { width:1%; white-space:nowrap; min-width:5.2rem; }
  td { min-width:15.5rem; }
  .sum { width:1%; min-width:0; white-space:nowrap; text-align:end; }
  tbody .sum { background:var(--muted,#8881); }
  .cell { display:grid; grid-template-columns:2.05rem minmax(0,1fr); gap:.28rem .5rem; align-items:center;
    --compact-select-padding:.45rem; }
  .cell + .cell { margin-top:.65rem; }
  button { font:inherit; color:inherit; background:var(--background,Canvas); padding:.38rem .55rem;
    border:1px solid var(--border,#8884); border-radius:.4rem; cursor:pointer; }
  button:disabled { opacity:.55; cursor:default; }
  button:enabled:hover { background:var(--muted,#8882); }
  .spool { display:flex; align-items:center; justify-content:center; grid-row:1/3; grid-column:1; padding:0;
    --spool-icon-size:2.05rem; width:2.05rem; background:transparent; border:none; }
  .choice { min-width:0; max-width:24rem; grid-column:2; overflow-wrap:anywhere; }
  .detail { grid-column:2; display:flex; align-items:baseline; gap:.36rem; line-height:1.35rem; flex-wrap:wrap; }
  .material { opacity:.83; font-size:.84rem; overflow-wrap:anywhere; }
  .notice { grid-column:1/-1; display:grid; justify-items:start; justify-self:start; gap:.4rem; overflow-wrap:anywhere; }
  .warning { color:var(--warning-text,#ba6012); }
  .value { margin-inline-start:auto; white-space:nowrap; font-size:.94rem; }
  /* Include the select's border so all labels start at the same position. */
  .spool-name, .detail, .empty { padding-inline-start:calc(1px + var(--compact-select-padding)); }
  .empty { grid-column:2; font-size:.82rem; opacity:.7; }
  tfoot { background:var(--muted,#8881); }
  tfoot td { text-align:end; }
  strong { font-weight:670; white-space:nowrap; font-size:1rem; }
  @media (max-width:640px) {
    th, td { padding-inline:.5rem; }
    th[scope=row] { min-width:4.25rem; white-space:normal; }
    td { min-width:13rem; }
    .cell { grid-template-columns:1.6rem minmax(0,1fr); gap:.25rem .35rem; }
    .spool { width:1.6rem; --spool-icon-size:1.6rem; }
  }
</style>
