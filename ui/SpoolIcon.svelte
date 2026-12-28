<script>
  import { colourGroup, hexColour } from './filament.js';
  import { spoolNeg, spoolPos } from './spool-art.js';

  let { filament, t, showName = false } = $props();
  const color = $derived(hexColour(filament?.color_hex));
  const colorName = $derived(color ? t('color_' + colourGroup(color)) : '');
  const names = $derived(showName ? [filament?.name, colorName] : [colorName]);
  const label = $derived([...new Set(names.filter(Boolean))].join(' · ') || t('spool'));
</script>

<span class="icon" style:--material-colour={color || '#888'} role="img" aria-label={label} title={label}>
  <span class="light" aria-hidden="true">{@html spoolPos}</span>
  <span class="dark" aria-hidden="true">{@html spoolNeg}</span>
</span>

<style>
  .icon { display:inline-block; flex:none; width:var(--spool-icon-size,1.35rem); height:var(--spool-icon-size,1.35rem); }
  .icon span, .icon :global(svg) { width:100%; height:100%; }
  .light, :global(.dark) .icon .dark { display:block; }
  .dark, :global(.dark) .icon .light { display:none; }
</style>
