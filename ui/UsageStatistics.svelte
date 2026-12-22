<script>
  import SelectMenu from './select-menu.js';
  import { onMount } from 'svelte';
  import { colourGroup } from './filament.js';

  let {host, inventory, variant = 'page'} = $props();
  const t = (key) => host.t(key);
  const periods = [7, 30, 365];
  const number = new Intl.NumberFormat(undefined, {maximumFractionDigits: 2});
  const percent = new Intl.NumberFormat(undefined, {style:'percent', maximumFractionDigits:1});
  const shortDate = new Intl.DateTimeFormat(undefined, {day:'numeric', month:'short', timeZone:'UTC'});
  let aggregate = $state({});
  let printers = $state([]);
  let printer = $state('');
  let data = $derived(printer ? printers.find((option) => option.id === printer)?.days ?? {} : aggregate);
  let units = $state('g');
  let mode = $state('');
  let materialPercent = $state(false);
  let colorPercent = $state(false);
  let period = $state(7);
  let failed = $state(false);
  let loaded = $state(false);
  let summaries = $derived(periods.map((days) => summarize(data, days)));
  let selected = $derived(summaries[periods.indexOf(period)]);
  let cardPeriod = $derived(variant === 'trend' ? summaries[1] : summaries[0]);
  let topMaterial = $derived(rank(cardPeriod.materials)[0]);

  function summarize(daily, days) {
    const now = new Date();
    const from = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() - days + 1))
      .toISOString().slice(0, 10);
    const total = {mm: 0, grams: 0, unknown: 0};
    const colors = new Map(), materials = new Map();
    function accumulate(target, key, value) {
      const current = target.get(key) ?? {mm: 0, grams: 0};
      target.set(key, {mm: current.mm + value.mm, grams: current.grams + value.grams});
    }
    for (const [date, item] of Object.entries(daily)) {
      if (date < from) continue;
      total.mm += item.total.mm;
      total.grams += item.total.grams;
      total.unknown += item.total.unknown_mm || 0;
      for (const [name, value] of Object.entries(item.materials ?? {})) {
        accumulate(materials, name || t('statsUnknown'), value);
      }
      for (const [hex, value] of Object.entries(item.colors ?? {})) {
        accumulate(colors, colourGroup(hex), value);
      }
    }
    return {days, total, colors, materials};
  }

  function value(entry) { return units === 'mm' ? entry.mm : entry.grams; }
  function amount(quantity) { return `${number.format(quantity)} ${units}`; }
  function rank(entries) {
    return [...entries].filter(([, totals]) => value(totals) > 0).sort((a,b) => value(b[1]) - value(a[1]));
  }
  function trend(days) {
    const now = new Date();
    return Array.from({length: days}, (_, i) => {
      const date = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() - days + 1 + i));
      const total = data[date.toISOString().slice(0, 10)]?.total;
      return {day: shortDate.format(date), amount: total ? value(total) : 0};
    });
  }

  const refresh = () => variant === 'page' ? inventory.refreshPrinterStatistics() : inventory.refreshStatistics();

  onMount(() => {
    const unsubscribe = inventory.subscribe((snapshot) => {
      units = snapshot.usageUnit;
      mode = snapshot.statisticsMode;
      if (variant === 'page') {
        aggregate = snapshot.printerStatistics?.total ?? {};
        printers = snapshot.printerStatistics?.printers ?? [];
        if (printer && !printers.some(({id}) => id === printer)) printer = '';
        failed = snapshot.printerStatisticsFailed === true;
        loaded = snapshot.printerStatisticsFailed !== undefined;
      } else {
        aggregate = snapshot.statistics ?? {};
        failed = snapshot.statisticsFailed === true;
        loaded = snapshot.statisticsFailed !== undefined;
      }
    });
    void refresh();
    const timer = setInterval(refresh, 30000);
    return () => { unsubscribe(); clearInterval(timer); };
  });
</script>

{#snippet chart(title, entries, colorChart, showPercent, changeDisplay)}
  {@const ranked = rank(entries).slice(0, 8)}
  {@const total = [...entries.values()].reduce((sum, entry) => sum + value(entry), 0)}
  <section class="chart">
    <div class="chart-toolbar">
      <h3>{title}</h3>
      <button class="unit-toggle" type="button" aria-pressed={showPercent}
        aria-label={`${title}: ${t('statsShowPercent')}`}
        title={showPercent ? t('statsShowAmount').replace('{unit}', units) : t('statsShowPercent')}
        onclick={() => changeDisplay(!showPercent)}>
        <span aria-hidden="true">{showPercent ? '%' : units}</span>
      </button>
    </div>
    {#if !ranked.length}
      <p>{t('statsEmpty')}</p>
    {:else}
      <ul>
        {#each ranked as [key, totals] (key)}
          {@const label = colorChart ? t('color_' + key) : key}
          <li>
            <div class="line"><span>{label}</span><strong>{showPercent ? percent.format(value(totals) / total) : amount(value(totals))}</strong></div>
            <div class="distribution-track" aria-hidden="true">
              <span style:--share={`${100 * value(totals) / (showPercent ? total : value(ranked[0][1]))}%`}></span>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  </section>
{/snippet}

{#snippet timeline(points, compact = false)}
  {@const max = Math.max(...points.map((point) => point.amount), 1)}
  <div class="timeline" class:small-timeline={compact} aria-label={t('statsDailyTrend')} role="img">
    {#each points as point}
      <span class="time-bar" class:empty-bar={point.amount === 0} style:--height={`${point.amount / max * 100}%`}
        title={`${point.day} · ${amount(point.amount)}`}></span>
    {/each}
  </div>
  {#if !compact}<div class="dates"><span>{points[0].day}</span><span>{points.at(-1).day}</span></div>{/if}
{/snippet}

<section class:dashboard-card={variant !== 'page'} class:long-card={variant === 'trend'} aria-label={t('statsTitle')}>
  {#if variant !== 'page' && !mode}
    <div class="card-head">
      <span>{t('statsPeriod' + cardPeriod.days)}</span>
      <a class="icon-link" href={host.pageHref('spools') + '?tab=statistics'} aria-label={t('statsOpen')} title={t('statsOpen')}>
        <span aria-hidden="true">↗</span>
      </a>
    </div>
  {/if}
  {#if mode}<p role="status">{t('statsHidden')}</p>
  {:else if !loaded}<p role="status">{t('loading')}</p>
  {:else if failed}
    <p role="status">{t('statsError')} <button type="button" onclick={refresh}>{t('retry')}</button></p>
  {:else if variant !== 'page'}
    <div class="card-metrics">
      <div>
        <strong class="quantity">{cardPeriod.total.mm > 0 ? amount(value(cardPeriod.total)) : '—'}</strong>
        {#if variant !== 'total'}<span>{t('statsDailyAverage')} · {cardPeriod.total.mm > 0 ? amount(value(cardPeriod.total) / cardPeriod.days) : '—'}</span>{/if}
      </div>
      {#if variant === 'trend' && topMaterial}
        <div><strong>{topMaterial[0]}</strong><span>{t('statsTopMaterial')} · {amount(value(topMaterial[1]))}</span></div>
      {/if}
    </div>
    {#if units === 'g' && cardPeriod.total.unknown > 0}
      <small>{number.format(cardPeriod.total.unknown)} mm · {t('statsMissingMass')}</small>
    {/if}
    {#if variant !== 'total'}{@render timeline(trend(cardPeriod.days), variant === 'compact')}{/if}
  {:else}
    <div class="printer-filter">
      <SelectMenu label={t('printer')} bind:value={printer} fit height="calc(1lh + .7rem + 2px)"
        options={[{value:'',label:t('statsAllPrinters')}, ...printers.map((option) => ({value:option.id,label:option.name || option.id}))]} />
    </div>
    <div class="overview">
      {#each summaries as {days, total} (days)}
        <section>
          <h3>{t('statsPeriod' + days)}</h3>
          <strong class="quantity">{total.mm > 0 ? amount(value(total)) : '—'}</strong>
          <span>{t('statsDailyAverage')} · {total.mm > 0 ? amount(value(total) / days) : '—'}</span>
          {#if units === 'g' && total.unknown > 0}
            <small>{number.format(total.unknown)} mm · {t('statsMissingMass')}</small>
          {/if}
        </section>
      {/each}
    </div>
    <section class="chart trend-panel">
      <div class="chart-head"><h2>{t('statsDailyTrend')}</h2><span>{t('statsPeriod30')}</span></div>
      {@render timeline(trend(30))}
    </section>
    <div class="chart-head">
      <h2>{t('statsBreakdown')}</h2>
      <SelectMenu label={t('statsPeriod')} bind:value={period} fit height="calc(1lh + .7rem + 2px)"
        options={periods.map((days) => ({value:days,label:t('statsPeriod' + days)}))} />
    </div>
    <div class="charts">
      {@render chart(t('statsMaterials'), selected.materials, false, materialPercent, (percentMode) => materialPercent = percentMode)}
      {@render chart(t('statsColors'), selected.colors, true, colorPercent, (percentMode) => colorPercent = percentMode)}
    </div>
  {/if}
</section>

<style>
  .printer-filter { display:flex; justify-content:flex-end; margin-bottom:.75rem; }
  h2,h3,p { margin: 0; }
  h2 { font-size: 1.05rem; }
  h3 { font-size: .95rem; }
  .overview,.charts { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,14rem),1fr)); gap:.8rem; }
  .overview section,.chart { display:grid; gap:.65rem; padding:1rem; border:1px solid var(--border,#777); border-radius:.75rem; background:var(--surface, transparent); }
  .overview section { border-top:2px solid #e78351; }
  .chart-head,.chart-toolbar,.line { display:flex; align-items:center; justify-content:space-between; flex-wrap:wrap; gap:.5rem; }
  .chart-head { margin:1.2rem 0 .65rem; }
  .chart-toolbar { min-height:2rem; }
  .unit-toggle { display:grid; place-items:center; box-sizing:border-box; width:2.35rem; height:2.35rem; padding:0;
    border-radius:.5rem; background:transparent; color:inherit; border:1px solid var(--border,#777); cursor:pointer; font-weight:600; }
  .unit-toggle:focus-visible { outline:2px solid #f47e45; outline-offset:2px; }
  .quantity { font-size:1.6rem; font-variant-numeric:tabular-nums; }
  .chart ul { list-style:none; margin:0; padding:0; display:grid; gap:.65rem; }
  .distribution-track { width:100%; height:.45rem; overflow:hidden; border-radius:.35rem;
    background:color-mix(in srgb,var(--border,#777) 55%,transparent); }
  .distribution-track span { display:block; height:100%; width:var(--share); background:#f47e45; }
  small { opacity:.8; }
  .dashboard-card { display:grid; gap:.5rem; align-content:start; padding:.1rem .75rem .6rem; }
  .card-head,.card-metrics,.dates { display:flex; align-items:center; justify-content:space-between; gap:.6rem; }
  .card-head span,.dates,.card-metrics span,.chart-head > span { opacity:.76; font-size:.8rem; }
  .card-metrics { flex-wrap:wrap; }
  .card-metrics div { display:grid; gap:.15rem; }
  .card-metrics div + div { text-align:end; }
  .icon-link { display:grid; place-items:center; width:1.75rem; height:1.75rem;
    color:inherit; border:1px solid var(--border,#777); border-radius:.5rem; text-decoration:none; flex:none; }
  .icon-link span { opacity:1; font-size:1.05rem; }
  .icon-link:hover { border-color:#f47e45; color:#f47e45; }
  .trend-panel { margin-top:.85rem; }
  .trend-panel .chart-head { margin:0; }
  .timeline { height:6rem; display:flex; align-items:end; gap:clamp(2px,.55vw,8px);
    border-bottom:1px solid var(--border,#777); padding-inline:1px;
    background:repeating-linear-gradient(to top,transparent 0 calc(33.333% - 1px),
      color-mix(in srgb,var(--border,#777) 55%,transparent) calc(33.333% - 1px) 33.333%); }
  .long-card .timeline { height:4rem; }
  .timeline.small-timeline { height:1.45rem; gap:.3rem; background:none; }
  .time-bar { flex:1; align-self:end; height:max(2px,var(--height)); min-width:0;
    border-radius:.2rem .2rem 0 0; background:#f47e45; }
  .time-bar.empty-bar { background:transparent; }
</style>
