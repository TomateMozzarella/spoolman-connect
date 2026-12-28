<script>
  let { label, icon, disabled = false, pressed, onclick } = $props();
</script>

<button type="button" class="icon" aria-label={label} title={label} {disabled} aria-pressed={pressed} {onclick}>
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    {#if icon === 'close'}
      <path d="m6 6 12 12M18 6 6 18" />
    {:else if icon === 'star'}
      <path d="m12 3 2.8 5.7 6.3.9-4.6 4.5 1.1 6.3-5.6-3-5.6 3 1.1-6.3-4.6-4.5 6.3-.9Z" />
    {:else if icon === 'scale'}
      <path d="M12 3v17m-5 1h10M4 7l8-2 8 2M4 7l-3 7h6L4 7Zm16 0-3 7h6l-3-7ZM1 14a3 3 0 0 0 6 0m10 0a3 3 0 0 0 6 0" />
    {/if}
  </svg>
</button>

<style>
  button.icon { display:inline-grid; place-items:center; flex:none; width:2.5rem; height:2.5rem; padding:0;
    border:0; border-radius:.4rem; background:transparent; color:inherit; box-shadow:none; }
  button.icon::before, button.icon::after { content:none; }
  button.icon:hover:not(:disabled) { background:var(--muted, #7772); }
  button.icon:focus-visible { outline:2px solid currentColor; outline-offset:1px; }
  button.icon:disabled { opacity:.5; }
  svg { width:1.2rem; height:1.2rem; }
  [aria-pressed="true"] svg { fill:currentColor; color:var(--primary, #f47e45); }
</style>
