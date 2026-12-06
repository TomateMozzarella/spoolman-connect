<script>
  import { onMount } from 'svelte';
  import { toolLabel } from './filament.js';

  let { host, details, finish } = $props();
  let dialog;
  let cancelButton;
  const t = (key) => host.t(key);

  onMount(() => {
    if (host.signal.aborted) {
      finish(false);
      return;
    }
    try {
      dialog.showModal();
      cancelButton.focus();
    } catch {
      finish(false);
    }
  });
</script>

<dialog bind:this={dialog} aria-labelledby="spoolman-confirm-print-title"
  onclose={() => finish(dialog.returnValue === 'print')}>
  <header>
    <h2 id="spoolman-confirm-print-title">{t('confirmPrinterFileTitle')}</h2>
    <p class="filename">{details.filename}</p>
  </header>
  <div class="content">
    <p>{t('printerFileCheckLimit')}</p>
    {#if details.tools.length}
      <ul>
        {#each details.tools as tool (tool.tool)}
          <li>
            <span>{toolLabel(t, tool.tool)}</span>
            <strong class:warning={!tool.spool_id}>{tool.spool_id ? `#${tool.spool_id}` : t('preflightUnassigned')}</strong>
            {#if tool.pending_mm > 0}<span class="warning">{t('preflightPending')}</span>{/if}
          </li>
        {/each}
      </ul>
    {:else}
      <p class="warning">{t('confirmMissing')}</p>
    {/if}
  </div>
  <form method="dialog">
    <button bind:this={cancelButton} value="cancel">{t('cancel')}</button>
    <button class="primary" value="print">{t('confirmPrinterFileStart')}</button>
  </form>
</dialog>

<style>
  dialog { position: fixed; inset: 0; margin: auto; box-sizing: border-box;
    width: min(32rem, calc(100% - 2rem)); max-height: calc(100dvh - 2rem);
    padding: 1.15rem; border: 1px solid var(--border, #777); border-radius: .75rem;
    background: var(--background, Canvas); color: var(--foreground, CanvasText); }
  dialog[open] { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; gap: .85rem; }
  dialog::backdrop { background: #0009; }
  h2, p { margin: 0; }
  h2 { font-size: 1.2rem; font-weight: 700; }
  .filename { overflow-wrap: anywhere; margin-top: .2rem; font-weight: 600; }
  .content { overflow: auto; }
  .content > p { margin-bottom: .65rem; }
  ul { list-style: none; margin: 0; padding: 0; border: 1px solid var(--border, #777); border-radius: .45rem; }
  li { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: .2rem .65rem; padding: .55rem .65rem; }
  li + li { border-top: 1px solid var(--border, #777); }
  li span.warning { grid-column: 1 / -1; }
  .warning { font-weight: 650; }
  form { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: .5rem; }
  button { border: 1px solid var(--border, #777); border-radius: .35rem; padding: .45rem .7rem; font-weight: 600; }
  button.primary { background: #ff733e; color: #201008; border-color: #ff733e; }
</style>
