<script>
  import { tick } from 'svelte';

  let { label, options, value = $bindable(), disabled = false, onchange, placeholder = '—',
    compact = false, fit = false, height, maxWidth } = $props();

  const id = $props.id();
  let anchor;
  let trigger;
  let menu;
  let opened = $state(false);
  let active = $state(-1);
  let search = '';
  let keyboard = $state(false);
  let lastKey = 0;
  let selected = $derived(options.findIndex((option) => option.value === value));
  let longestLabel = $derived(fit
    ? options.reduce((longest, option) => option.label.length > longest.length ? option.label : longest, '')
    : '');
  let focusedOption = $derived(opened && active >= 0 ? id + '-' + active : undefined);

  function close() {
    opened = false;
    keyboard = false;
    search = '';
    lastKey = 0;
  }

  function show(direction = 1) {
    active = selected >= 0 && !options[selected].disabled ? selected : edge(direction);
    opened = true;
  }

  function edge(direction) {
    return direction > 0
      ? options.findIndex((option) => !option.disabled)
      : options.findLastIndex((option) => !option.disabled);
  }

  function move(direction) {
    let candidate = active < 0 ? edge(direction) : active + direction;
    while (candidate >= 0 && candidate < options.length && options[candidate].disabled) candidate += direction;
    if (candidate >= 0 && candidate < options.length) active = candidate;
  }

  function pick(index) {
    const option = options[index];
    if (!option || option.disabled) return;
    close();
    if (option.value === value) return;
    value = option.value;
    onchange?.(value);
  }

  function typeAhead(key) {
    const now = Date.now();
    const prefix = now - lastKey > 700 ? '' : search;
    search = prefix + key.toLocaleLowerCase();
    lastKey = now;
    const repeated = prefix && [...search].every((letter) => letter === search[0]);
    const term = repeated ? search[0] : search;
    const start = !prefix || repeated ? active + 1 : Math.max(active, 0);
    for (let offset = 0; offset < options.length; offset++) {
      const index = (start + offset) % options.length;
      const option = options[index];
      if (!option.disabled && option.label.toLocaleLowerCase().startsWith(term)) {
        active = index;
        return;
      }
    }
  }

  function keydown(event) {
    const { key } = event;
    switch (key) {
      case 'Escape':
        if (!opened) return;
        event.stopPropagation();
        close();
        break;
      case 'ArrowDown':
      case 'ArrowUp': {
        const direction = key === 'ArrowDown' ? 1 : -1;
        if (opened) move(direction);
        else show(direction);
        break;
      }
      case 'Home':
      case 'End':
        if (!opened) show();
        active = edge(key === 'Home' ? 1 : -1);
        break;
      case 'Enter':
      case ' ':
        if (opened) pick(active);
        else show();
        break;
      case 'Tab':
        close();
        return;
      default:
        if (key.length !== 1 || event.ctrlKey || event.metaKey || event.altKey) return;
        if (!opened) show();
        typeAhead(key);
    }
    if (opened) keyboard = true;
    event.preventDefault();
  }

  $effect(() => {
    if (!opened || disabled) {
      if (opened) close();
      return;
    }
    const document = trigger.ownerDocument;
    const window = document.defaultView;
    // A portal outside a modal dialog would be inert. Mount inside the dialog
    // in that case, and let the popover top layer escape its clipping area.
    const host = trigger.closest('dialog[open]') ?? document.body;
    const theme = window.getComputedStyle(trigger);
    for (const property of ['--popover', '--card', '--surface', '--foreground', '--border', '--primary']) {
      menu.style.setProperty(property, theme.getPropertyValue(property));
    }
    menu.style.font = theme.font;
    menu.style.direction = theme.direction;
    host.append(menu);
    menu.showPopover();

    function place() {
      const rect = trigger.getBoundingClientRect();
      if (!rect.width || rect.bottom < 0 || rect.top > window.innerHeight) {
        close();
        return;
      }
      const gap = 4;
      const below = Math.max(0, window.innerHeight - rect.bottom - gap);
      const above = Math.max(0, rect.top - gap);
      menu.style.width = rect.width + 'px';
      const desired = Math.min(288, menu.scrollHeight + 2);
      const up = below < desired && above > below;
      menu.style.maxHeight = Math.min(288, up ? above : below) + 'px';
      menu.style.transformOrigin = up ? 'center bottom' : 'center top';
      menu.style.left = rect.left + 'px';
      menu.style.top = (up ? rect.top - gap - menu.offsetHeight : rect.bottom + gap) + 'px';
    }

    function outside(event) {
      if (!event.composedPath().includes(trigger) && !event.composedPath().includes(menu)) close();
    }

    function scroll(event) {
      if (event.target !== menu) place();
    }

    place();
    const motion = window.matchMedia('(prefers-reduced-motion: reduce)');
    const from = menu.style.transformOrigin.endsWith('bottom') ? 4 : -4;
    const animation = !motion.matches && menu.animate(
      [{opacity:0,transform:`translateY(${from}px) scaleY(.95)`},{opacity:1,transform:'none'}],
      {duration:150,easing:'cubic-bezier(.2,.8,.2,1)'});
    document.addEventListener('pointerdown', outside, true);
    document.addEventListener('scroll', scroll, true);
    window.addEventListener('resize', place);
    const resize = new ResizeObserver(place);
    resize.observe(trigger);
    return () => {
      animation?.cancel?.();
      resize.disconnect();
      document.removeEventListener('pointerdown', outside, true);
      document.removeEventListener('scroll', scroll, true);
      window.removeEventListener('resize', place);
      menu.hidePopover();
      if (anchor.isConnected) anchor.append(menu);
      else menu.remove();
    };
  });

  $effect(() => {
    const option = focusedOption;
    if (!option) return;
    tick().then(() => {
      if (focusedOption !== option) return;
      const row = menu.ownerDocument.getElementById(option);
      if (!row) return;
      const bounds = menu.getBoundingClientRect();
      const item = row.getBoundingClientRect();
      if (item.top < bounds.top) menu.scrollTop -= bounds.top - item.top + 5;
      if (item.bottom > bounds.bottom) menu.scrollTop += item.bottom - bounds.bottom + 5;
    });
  });
</script>

<div class="select-menu" bind:this={anchor} style:max-width={maxWidth} style:--select-height={height} class:compact class:fit>
  {#if fit}<span class="reserve" aria-hidden="true">{longestLabel}</span>{/if}
  <button type="button" class="trigger" bind:this={trigger} role="combobox" aria-label={label}
    aria-expanded={opened} aria-controls={id} aria-activedescendant={focusedOption} {disabled}
    onkeydown={keydown} onblur={close} onclick={() => opened ? close() : show()}>
    <span>{options[selected]?.label ?? placeholder}</span>
    <svg viewBox="0 0 12 12" aria-hidden="true"><path d="m2 4 4 4 4-4" /></svg>
  </button>
  <div class="items" bind:this={menu} popover="manual" role="listbox" aria-label={label} {id}>
    {#each options as option, index (option.value)}
      <button type="button" role="option" tabindex="-1" aria-selected={value === option.value}
        id={id + '-' + index} class:highlight={keyboard && index === active} disabled={option.disabled}
        onmousedown={(event) => event.preventDefault()} onclick={() => pick(index)}>
        <span>{option.label}</span>
        {#if value === option.value}
          <svg viewBox="0 0 12 12" aria-hidden="true"><path d="m2 6 2.5 2.5L10 3" /></svg>
        {/if}
      </button>
    {/each}
  </div>
</div>

<style>
  .select-menu { display:grid; min-width:0; width:100%; }
  .select-menu.fit { width:max-content; max-width:100%; }
  .fit > :is(.reserve,.trigger) { grid-area:1/1; }
  .reserve { visibility:hidden; overflow:hidden; padding-inline:calc(.65rem + 1px) calc(1.1rem + 13px); white-space:nowrap; }
  .trigger { display:flex; align-items:center; justify-content:space-between; gap:.45rem; width:100%; min-width:0;
    height:var(--select-height,calc(1lh + .9rem + 2px)); box-sizing:border-box; padding:0 .65rem;
    color:var(--foreground,inherit); background:var(--background,Canvas); border:1px solid var(--border,#777);
    border-radius:.5rem; font:inherit; text-align:start; cursor:pointer; }
  .compact .trigger { height:var(--select-height,2.1rem); padding-inline:.45rem; }
  .trigger > span { min-width:0; overflow:hidden; white-space:nowrap; text-overflow:ellipsis; }
  .trigger:disabled { opacity:.55; cursor:default; }
  .trigger:enabled:is(:hover,[aria-expanded=true]) {
    background:color-mix(in srgb,var(--background,Canvas) 94%,var(--foreground,CanvasText)); }
  .trigger:focus-visible { outline:1px solid color-mix(in srgb,var(--foreground,CanvasText) 55%,transparent); outline-offset:2px; }
  svg { flex:none; width:12px; height:12px; fill:none; stroke:currentColor; stroke-width:1.55; stroke-linecap:round;
    stroke-linejoin:round; transition:transform .15s ease; }
  [aria-expanded=true] svg { transform:rotate(180deg); }
  @media (prefers-reduced-motion:reduce) { svg { transition:none; } }

  .items { position:fixed; z-index:10150; inset:auto; box-sizing:border-box; margin:0; padding:.3rem; overflow-y:auto;
    overscroll-behavior:contain; scrollbar-width:none; color:var(--foreground,CanvasText);
    background:var(--popover,var(--card,var(--surface,Canvas))); border:1px solid var(--border,#777);
    border-radius:.65rem; box-shadow:0 14px 34px rgba(0,0,0,.45); }
  .items button { display:flex; align-items:center; justify-content:space-between; gap:.25rem; width:100%; min-height:2.15rem;
    padding:.36rem .55rem; border:0; border-radius:.4rem; color:inherit; background:transparent; font:inherit;
    text-align:start; overflow-wrap:anywhere; cursor:pointer; }
  .items button + button { margin-top:2px; }
  .items button span { min-width:0; }
  .items button:disabled { opacity:.55; cursor:default; }
  .items button[aria-selected=true] { background:color-mix(in srgb,var(--primary,#ef7c45) 21%,transparent); }
  .items button:enabled:not([aria-selected=true]):hover { background:color-mix(in srgb,var(--popover,var(--card,Canvas)) 88%,var(--foreground,CanvasText)); }
  .items button { box-shadow:none; outline:none; }
  .items button.highlight, .items button:focus-visible { outline:2px solid var(--primary,#ef7c45); outline-offset:-2px; }
  .items button svg { color:var(--primary,#ef7c45); }
</style>
