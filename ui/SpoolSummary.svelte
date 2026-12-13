<script>
  import { spoolNeg, spoolPos } from './spool-art.js';
  import { colourGroup, hexColour, remainingFraction } from './filament.js';
  let { spool, id, label, t, showRest = true, children } = $props();
  const hex = $derived(hexColour(spool?.filament?.color_hex));
  const fraction = $derived(remainingFraction(spool));
  const mass = new Intl.NumberFormat(undefined, {maximumFractionDigits:2});
</script>

<div class="spool-summary">
  <span class="art" style:--material-colour={hex || '#888'} aria-hidden="true">
    <span class="light">{@html spoolPos}</span><span class="dark">{@html spoolNeg}</span>
  </span>
  <div class="identity">
    <small>{label}</small>
    <div><strong>{spool?.filament?.name || (id ? '—' : t('unassigned'))}</strong>{#if id} <span>#{id}</span>{/if}</div>
    {#if spool?.filament}
      <small>{[spool.filament.vendor?.name, spool.filament.material, hex && t('color_' + colourGroup(hex))].filter(Boolean).join(' · ')}</small>
    {/if}
  </div>
  {@render children?.()}
</div>
{#if showRest && Number.isFinite(spool?.remaining_weight)}
  <div class="rest" style:--spool-color={hex || '#888'}>
    <span>{t('preflightAvailable')}</span><strong>{mass.format(spool.remaining_weight)} g</strong>
    {#if fraction !== null}<progress max={1} value={fraction} aria-label={t('weight')}></progress>{/if}
  </div>
{/if}

<style>
  .spool-summary { display:flex; align-items:center; gap:.65rem; min-width:0; flex-wrap:wrap; }
  .art { width:2.55rem; height:2.9rem; flex:none; }
  .art :global(svg) { width:100%; height:100%; }
  .dark { display:none; }
  @media (prefers-color-scheme:dark) { .dark { display:block; } .light { display:none; } }
  :global(.dark) .art .dark { display:block; }
  :global(.dark) .art .light { display:none; }
  .identity { flex:1 1 9rem; overflow-wrap:anywhere; display:grid; gap:.12rem; }
  .identity strong + span { margin-inline-start:.35rem; }
  .identity small,.identity span,.rest span { opacity:.76; }
  .rest { display:flex; flex-wrap:wrap; justify-content:space-between; gap:.25rem .5rem; margin-top:.4rem; font-size:.8rem; }
  progress { appearance:none; flex-basis:100%; width:100%; height:.38rem; background:var(--border,#666); border:0; border-radius:.4rem; overflow:hidden; }
  progress::-webkit-progress-bar { background:var(--border,#666); }
  progress::-webkit-progress-value { background:var(--spool-color); border-radius:.4rem; }
  progress::-moz-progress-bar { background:var(--spool-color); }
</style>
