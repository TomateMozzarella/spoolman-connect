<script>
  import { onDestroy } from 'svelte';
  let {host} = $props();
  let dialog;
  let cancelButton;
  let message = $state('');
  let finish;
  const t = (key) => host.t(key);

  export function ask(text) {
    if (!dialog || finish || host.signal.aborted) return Promise.resolve(false);
    return new Promise((resolve) => {
      message = text;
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
    resolve?.(confirmed);
  }

  onDestroy(() => settle(false));
</script>

<dialog bind:this={dialog} aria-label={t('confirmActionTitle')} onclose={() => settle(dialog.returnValue === 'yes')}>
  <h2>{t('confirmActionTitle')}</h2>
  <p>{message}</p>
  <form method="dialog">
    <button value="no" bind:this={cancelButton}>{t('cancel')}</button>
    <button class="primary" value="yes">{t('confirmAction')}</button>
  </form>
</dialog>

<style>
  dialog { box-sizing:border-box; width:min(34rem,calc(100% - 2rem)); max-height:calc(100dvh - 2rem);
    overflow:auto; background:var(--surface,Canvas); color:var(--foreground,CanvasText); border:1px solid var(--border,#777);
    border-radius:.65rem; padding:1.15rem; }
  dialog::backdrop { background:#0009; }
  h2 { margin:0; font-size:1.15rem; }
  p { white-space:pre-line; overflow-wrap:anywhere; margin:.85rem 0 1.15rem; }
  form { display:flex; flex-wrap:wrap; justify-content:flex-end; gap:.45rem; }
  button { border:1px solid var(--border,#777); border-radius:.4rem; padding:.45rem .7rem; }
  .primary { background:#f47e45; color:#211008; border-color:#f47e45; }
</style>
