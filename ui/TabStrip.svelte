<script>
  let { label, items, selected, onchange } = $props();
  let track = $state();
  let indicator = $state();

  $effect(() => {
    const current = selected;
    const count = items.length;
    if (!track || !indicator || !count) return;
    const buttons = [...track.querySelectorAll('button')];
    const button = buttons.find((element) => element.dataset.tab === current);
    if (!button) return;
    function place() {
      const area = track.getBoundingClientRect();
      const bounds = button.getBoundingClientRect();
      indicator.style.setProperty('--tab-x', bounds.left - area.left + 'px');
      indicator.style.setProperty('--tab-width', bounds.width + 'px');
      indicator.style.opacity = '1';
    }
    place();
    const observer = new ResizeObserver(place);
    observer.observe(track);
    for (const item of buttons) observer.observe(item);
    return () => observer.disconnect();
  });
</script>

<nav class="tab-strip" aria-label={label}>
  <div class="track" bind:this={track}>
    <span class="indicator" aria-hidden="true" bind:this={indicator}></span>
    {#each items as item (item.id)}
      <button type="button" data-tab={item.id} aria-pressed={selected === item.id} onclick={() => onchange(item.id)}>
        {item.label}{#if item.count}<span>{item.count}</span>{/if}
      </button>
    {/each}
  </div>
</nav>

<style>
  .tab-strip { flex-shrink:0; overflow-x:auto; scrollbar-width:none; border-bottom:1px solid var(--border,#777); }
  .track { position:relative; display:flex; gap:.3rem .9rem; min-width:100%; width:max-content; }
  button { position:relative; flex:none; white-space:nowrap; padding:.55rem .65rem .62rem;
    color:inherit; font:inherit; font-weight:600; border:0; border-radius:.45rem .45rem 0 0;
    background:transparent; cursor:pointer; }
  button:hover { background:var(--muted,#8882); }
  button:focus-visible { outline:2px solid currentColor; outline-offset:-3px; }
  button span { display:inline-block; margin-inline-start:.35rem; padding:.05rem .3rem; font-size:.8em;
    border-radius:.35rem; background:var(--muted,#8882); }
  .indicator { position:absolute; pointer-events:none; z-index:1; bottom:0; left:0; width:var(--tab-width,0px);
    height:3px; border-radius:1rem 1rem 0 0; background:var(--primary,#ef7c45);
    transform:translateX(var(--tab-x,0px)); opacity:0; }
  @media (prefers-reduced-motion:no-preference) {
    .indicator { transition:transform .2s cubic-bezier(.2,.8,.2,1), width .2s cubic-bezier(.2,.8,.2,1); }
  }
</style>
