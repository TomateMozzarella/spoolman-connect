<script>
  import IconButton from './icon-button.js';
  import { onDestroy } from 'svelte';
  let {host} = $props();
  let dialog;
  let cancelButton;
  let message = $state('');
  let dismiss = $state();
  let hideAgain = $state(false);
  let finish;
  const t = (key) => host.t(key);

  export function ask(text, dismissNotice) {
    if (!dialog || finish || host.signal.aborted) return Promise.resolve(false);
    return new Promise((resolve) => {
      message = text;
      dismiss = dismissNotice;
      hideAgain = false;
      finish = resolve;
      dialog.returnValue = '';
      try {
        dialog.showModal();
        cancelButton.focus();
      } catch {
        settle(false);
      }
    });
  }

  function settle(confirmed) {
    const resolve = finish;
    finish = undefined;
    if (confirmed && hideAgain) dismiss?.();
    dismiss = undefined;
    resolve?.(confirmed);
  }

  onDestroy(() => settle(false));
</script>

<dialog bind:this={dialog} aria-label={t('confirmActionTitle')} onclose={() => settle(dialog.returnValue === 'yes')}>
  <header><h2>{t('confirmActionTitle')}</h2>
    <IconButton label={t('close')} icon="close" onclick={() => dialog.close('no')} />
  </header>
  <p>{message}</p>
  <form method="dialog">
    {#if dismiss}
      <label><input type="checkbox" bind:checked={hideAgain} /> {t('hidePrintWarning')}</label>
    {/if}
    <button value="no" bind:this={cancelButton}>{t('cancel')}</button>
    <button class="primary" value="yes">{t('confirmAction')}</button>
  </form>
</dialog>

<style>
  dialog { position:fixed; inset:0; margin:auto; box-sizing:border-box; width:min(34rem,calc(100% - 2rem));
    height:fit-content; max-height:calc(100dvh - 2rem);
    overflow:auto; background:var(--surface,Canvas); color:var(--foreground,CanvasText); border:1px solid var(--border,#777);
    border-radius:.65rem; padding:1.15rem; }
  dialog::backdrop { background:#0009; }
  header { display:flex; align-items:center; justify-content:space-between; }
  h2 { margin:0; font-size:1.15rem; }
  p { white-space:pre-line; overflow-wrap:anywhere; margin:.85rem 0 1.15rem; }
  form { display:flex; flex-wrap:wrap; justify-content:flex-end; gap:.45rem; }
  form label { flex-basis:100%; display:flex; align-items:center; gap:.5rem; margin-bottom:.35rem; }
  button { border:1px solid var(--border,#777); border-radius:.5rem; padding:.45rem .7rem; }
  .primary { background:#f47e45; color:#211008; border-color:#f47e45; }
</style>
