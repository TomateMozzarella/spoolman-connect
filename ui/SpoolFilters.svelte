<script>
  import { colourGroup } from './filament.js';
  let {t, spools, disabled, showFavorites, material = $bindable(''), color = $bindable(''),
    vendor = $bindable(''), onlyFavorites = $bindable(false)} = $props();
  const collator = new Intl.Collator(undefined, {sensitivity:'base'});
  const values = (field) => [...new Set(spools.map(field).filter(Boolean))]
    .sort((a,b) => collator.compare(a,b));
  const materials = $derived(values((spool) => spool.filament?.material));
  const colors = $derived(values((spool) => colourGroup(spool.filament?.color_hex))
    .sort((a,b) => collator.compare(t('color_' + a), t('color_' + b))));
  const vendors = $derived(values((spool) => spool.filament?.vendor?.name));
</script>

<div class="filters">
  <select aria-label={t('material')} bind:value={material} {disabled}>
    <option value="">{t('allMaterials')}</option>
    {#each materials as name}<option value={name}>{name}</option>{/each}
  </select>
  <select aria-label={t('color')} bind:value={color} {disabled}>
    <option value="">{t('pickerAllColors')}</option>
    {#each colors as group}<option value={group}>{t('color_' + group)}</option>{/each}
  </select>
  <select aria-label={t('vendor')} bind:value={vendor} {disabled}>
    <option value="">{t('pickerAllVendors')}</option>
    {#each vendors as name}<option value={name}>{name}</option>{/each}
  </select>
  {#if showFavorites}
    <button type="button" aria-pressed={onlyFavorites} {disabled} onclick={() => onlyFavorites = !onlyFavorites}>★ {t('favorites')}</button>
  {/if}
</div>

<style>
  .filters { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,6rem),1fr)); gap:.35rem; width:100%; }
  select,button { box-sizing:border-box; width:100%; min-width:0; height:2.1rem; font:inherit; font-size:.8rem; color:inherit; background:var(--surface,Canvas); border:1px solid var(--border,#888); border-radius:.35rem; padding:.25rem .4rem; }
  button[aria-pressed="true"] { border-color:#ff733e; }
  :is(select,button):disabled { opacity:.55; }
</style>
