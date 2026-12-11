<script>
  import { onMount, tick } from 'svelte';
  let {host, inventory} = $props();
  let status = $state('');
  let exporting = $state(false);
  let content = $state('');
  let viewport = $state();
  let pending;
  let active = false;
  const t = (key) => host.t(key);

  function readLog() {
    pending ??= refreshLog().finally(() => { pending = undefined; });
    return pending;
  }

  async function refreshLog() {
    try {
      const current = await inventory.moduleLog();
      if (!active) return;
      const follow = !viewport || viewport.scrollHeight - viewport.scrollTop - viewport.clientHeight < 2;
      const changed = current !== content;
      content = current;
      status = current ? '' : t('logEmpty');
      if (follow && changed) {
        await tick();
        if (viewport) viewport.scrollTop = viewport.scrollHeight;
      }
      return current;
    } catch (error) {
      if (active) status = t(error.status === 403 ? 'logExportForbidden' : 'logReadFailed');
    }
  }

  async function exportLog() {
    exporting = true;
    try {
      const current = await readLog();
      if (!current || !active) return;
      const url = URL.createObjectURL(new Blob([current, '\n'], {type: 'text/plain;charset=utf-8'}));
      const link = document.createElement('a');
      link.href = url;
      link.download = `spoolman-connect-${new Date().toISOString().slice(0, 10)}.log`;
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } finally {
      exporting = false;
    }
  }
  onMount(() => {
    active = true;
    void readLog();
    const timer = setInterval(readLog, 5000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  });
</script>

<section>
  <div class="actions">
    <p>{t('logExportHint')}</p>
    <button type="button" onclick={exportLog} disabled={exporting || !content}>{t('logDownload')}</button>
  </div>
  {#if content}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (Allow keyboard users to scroll the log.) -->
    <pre bind:this={viewport} tabindex="0">{content}</pre>
  {/if}
  {#if status}<p role="status">{status}</p>{/if}
</section>

<style>
  section { display:grid; grid-template-columns:minmax(0,1fr); gap:.75rem; padding:.65rem 0 0; }
  p { margin:0; }
  button { border:1px solid var(--border,#777); border-radius:.4rem; padding:.45rem .7rem; }
  .actions { display:flex; justify-content:space-between; align-items:center; flex-wrap:wrap; gap:.65rem; }
  .actions button { margin-inline-start:auto; }
  .actions p { font-size:.9rem; opacity:.82; }
  pre { box-sizing:border-box; margin:0; max-height:calc(18em + 1.4rem + 2px); line-height:1.5; overflow:auto; padding:.7rem;
    border:1px solid var(--border,#777); border-radius:.4rem; white-space:pre-wrap; overflow-wrap:anywhere; }
</style>
