<script>
  import IconButton from './icon-button.js';
  let { t, value = $bindable(''), input = $bindable(), disabled, showFavorites, onlyFavorites = $bindable(false) } = $props();
</script>

<div class="search">
  <input type="search" bind:this={input} bind:value aria-label={t('preflightSpoolSearch')}
    placeholder={t('preflightSpoolSearchHint')} {disabled} />
  {#if showFavorites}
    <IconButton label={t('onlyFavorites')} icon="star" pressed={onlyFavorites} {disabled}
      onclick={() => onlyFavorites = !onlyFavorites} />
  {/if}
</div>

<style>
  .search { display:flex; align-items:center; min-width:0; gap:.2rem; }
  input { flex:1; min-width:0; width:100%; min-height:2.5rem; padding:.45rem .65rem;
    color:inherit; font:inherit; border:1px solid var(--border,#888); border-radius:.5rem; background:var(--surface,Canvas); }
</style>
