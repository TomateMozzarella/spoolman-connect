<script>
  let { text } = $props();
  const id = $props.id();
  let trigger = $state();
  let panel = $state();
  let open = $state(false);

  function position() {
    const anchor = trigger.getBoundingClientRect();
    const width = document.documentElement.clientWidth;
    const height = document.documentElement.clientHeight;
    if (anchor.bottom <= 0 || anchor.top >= height || anchor.right <= 0 || anchor.left >= width) {
      panel.hidePopover();
      return;
    }
    const gap = 6;
    const edge = 8;
    const below = height - anchor.bottom - gap - edge;
    const above = anchor.top - gap - edge;
    const placeAbove = below < panel.scrollHeight && above > below;
    panel.style.maxHeight = Math.max(0, placeAbove ? above : below) + 'px';
    panel.style.left = Math.max(edge, Math.min(anchor.right - panel.offsetWidth, width - panel.offsetWidth - edge)) + 'px';
    panel.style.top = (placeAbove ? anchor.top - gap - panel.offsetHeight : anchor.bottom + gap) + 'px';
    panel.style.visibility = 'visible';
  }

  $effect(() => {
    if (!open) return;
    position();
    const listener = new AbortController();
    window.addEventListener('scroll', position, {capture:true, passive:true, signal:listener.signal});
    window.addEventListener('resize', position, {signal:listener.signal});
    return () => listener.abort();
  });
</script>

<span class="action-info">
  <button type="button" bind:this={trigger} popovertarget={id} title={open ? undefined : text} aria-label={text}>ⓘ</button>
  <span {id} bind:this={panel} class="hint" popover="auto"
    onbeforetoggle={(event) => { if (event.newState === 'open') panel.style.visibility = 'hidden'; }}
    ontoggle={(event) => open = event.newState === 'open'}>{text}</span>
</span>

<style>
  .action-info { display:inline-flex; flex:none; }
  button { display:grid; place-items:center; box-sizing:border-box; width:1.55rem; min-width:1.55rem;
    min-height:1.9rem; padding:0; border:0; border-radius:.4rem; background:transparent; color:#e7a36f; font-size:1rem; line-height:1; }
  button:is(:hover,:focus-visible) { background:var(--muted,#8882); }
  .hint { visibility:hidden; position:fixed; inset:0 auto auto 0; box-sizing:border-box; width:max-content;
    max-width:min(16rem,calc(100vw - 1rem)); margin:0; padding:.6rem .75rem; overflow:auto;
    color:var(--foreground,CanvasText); background:var(--popover,var(--card,var(--surface,Canvas)));
    border:1px solid var(--border,#777); border-radius:.55rem; box-shadow:0 .6rem 1.5rem #0005;
    font-size:.85rem; line-height:1.45; text-align:start; white-space:normal; overflow-wrap:break-word; }
</style>
