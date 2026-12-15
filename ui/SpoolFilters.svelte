<script>
  import SelectMenu from './select-menu.js';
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
  <SelectMenu label={t('material')} bind:value={material} {disabled} compact
    options={[{value:'',label:t('allMaterials')}, ...materials.map((name) => ({value:name,label:name}))]} />
  <SelectMenu label={t('color')} bind:value={color} {disabled} compact
    options={[{value:'',label:t('pickerAllColors')}, ...colors.map((group) => ({value:group,label:t('color_' + group)}))]} />
  <SelectMenu label={t('vendor')} bind:value={vendor} {disabled} compact
    options={[{value:'',label:t('pickerAllVendors')}, ...vendors.map((name) => ({value:name,label:name}))]} />
  {#if showFavorites}
    <button type="button" aria-pressed={onlyFavorites} {disabled} onclick={() => onlyFavorites = !onlyFavorites}>★ {t('favorites')}</button>
  {/if}
</div>

<style>
  .filters { font-size:.8rem; display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,6rem),1fr)); gap:.35rem; width:100%; }
  button { box-sizing:border-box; width:100%; min-width:0; height:2.1rem; font:inherit; color:inherit; background:var(--surface,Canvas); border:1px solid var(--border,#888); border-radius:.5rem; padding:.25rem .4rem; }
  button[aria-pressed="true"] { border-color:#ff733e; }
  button:disabled { opacity:.55; }
</style>
