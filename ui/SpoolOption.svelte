<script>
  import { hexColour } from './filament.js';
  let { spool, selected, favorite, disabled, onclick } = $props();
  const mass = new Intl.NumberFormat(undefined, { maximumFractionDigits:2 });
</script>

<button type="button" aria-pressed={selected} {disabled} {onclick}>
  <span class="swatch" style:background={hexColour(spool.filament.color_hex) || 'transparent'} aria-hidden="true"></span>
  <span class="label"><strong>{spool.filament.name} · <span class="spool-number">#{spool.id}{#if favorite}<span class="favorite-mark" aria-hidden="true">★</span>{/if}</span></strong>
    <small>{[spool.filament.vendor?.name, spool.filament.material, spool.location].filter(Boolean).join(' · ') || '—'}</small>
  </span>
  <span class="mass">{Number.isFinite(spool.remaining_weight) ? mass.format(spool.remaining_weight) + ' g' : '—'}</span>
</button>

<style>
  button { box-sizing:border-box; width:100%; display:flex; align-items:center; gap:.55rem; text-align:start; padding:.45rem .6rem; color:inherit; background:var(--muted,transparent); border:1px solid var(--border,#888); border-radius:.4rem; }
  button[aria-pressed="true"] { border-color:#ff733e; }
  button:disabled { opacity:.55; }
  .swatch { flex:none; width:.75rem; height:.75rem; border:1px solid var(--border,#888); border-radius:.2rem; }
  .label { min-width:0; flex:1; overflow-wrap:anywhere; }
  .spool-number { white-space:nowrap; }
  .favorite-mark { color:#f47e45; margin-inline-start:.35rem; }
  small { display:block; opacity:.8; }
  .mass { flex:none; font-variant-numeric:tabular-nums; }
</style>
