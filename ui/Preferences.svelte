<script>
  import { onMount } from 'svelte';
  import ConfirmAction from './confirm-action.js';
  import LogSettings from './log-settings.js';
  let {host, inventory, tablePreferences, busy = $bindable(false)} = $props();
  const t = (key) => host.t(key);
  const defaults = {
    usage_unit:'g', history_retention:'90', statistics_retention:'365',
    statistics_mode:'visible', retry_unconfirmed_bookings:false, log_successful_bookings:true,
    log_unassigned_usage:true, confirm_spool_before_print:true, preflight_material_warning:true,
    preflight_spool_suggestions:true,
    backup_enabled:false, backup_hours:24, backup_keep:7, backup_folder:'',
  };
  let form = $state({...defaults});
  let saved = $state(null);
  let forbidden = $state(false);
  let status = $state('');
  let confirmation = $state();
  let logOpen = $state(false);
  let backupText = $state('');
  let backupPreview = $state(null);
  let backupFile = $state('');
  let backupStatus = $state('');
  let exportStatus = $state('');
  let filePicker = $state();
  let disabled = $derived(!saved || busy);
  let dirty = $derived(saved && Object.keys(defaults).some((key) => form[key] !== preferenceValue(saved.values[key], defaults[key])));

  async function load() {
    saved = await inventory.preferences();
    form = Object.fromEntries(Object.entries(defaults).map(([key, fallback]) => {
      const value = saved.values[key];
      return [key, preferenceValue(value, fallback)];
    }));
  }

  function preferenceValue(value, fallback) {
    return value == null || value === '' || (value === 0 && typeof fallback === 'number') ? fallback : value;
  }

  onMount(() => { void load().catch((error) => {
    forbidden = error.status === 403;
    status = t(forbidden ? 'preferencesForbidden' : 'preferencesLoadFailed');
  }); });

  async function apply(event) {
    event.preventDefault();
    if (disabled || !dirty) return;
    busy = true;
    status = '';
    try {
      saved = await inventory.preferences({version:saved.version, values:$state.snapshot(form)});
      status = t('preferencesSaved');
    } catch (error) {
      if (error.code === 'spoolman-connect/BACKUP_FOLDER') {
        status = t('backupFolderFailed');
      } else if (error.status === 412) {
        await load().catch(() => {});
        status = t('preferencesConflict');
      } else {
        status = t('preferencesWriteFailed');
      }
    } finally {
      busy = false;
    }
  }

  async function reset() {
    if (busy || !await confirmation.ask(t('statsResetConfirm'))) return;
    busy = true;
    status = '';
    try {
      await inventory.resetStatistics();
      status = t('statsResetDone');
    } catch {
      status = t('preferencesWriteFailed');
    } finally {
      busy = false;
    }
  }

  function backupError(error) {
    const key = {
      BACKUP_INVALID:'backupInvalid', BACKUP_MATCH:'backupMatch', BACKUP_ENDPOINT:'backupEndpoint',
      BACKUP_CHANGED:'backupChanged', BACKUP_PRINTING:'backupPrinting',
      BACKUP_LIMIT:'backupTransferLimit',
    }[error.code?.split('/').at(-1)];
    return t(key || 'backupFailed');
  }

  async function exportData() {
    if (busy) return;
    busy = true;
    exportStatus = '';
    try {
      const {data} = await inventory.backup('export');
      const bytes = Uint8Array.fromBase64(data);
      const stream = new Blob([bytes]).stream().pipeThrough(new DecompressionStream('gzip'));
      const url = URL.createObjectURL(new Blob([await new Response(stream).arrayBuffer()], {type:'application/json'}));
      const link = document.createElement('a');
      link.href = url;
      link.download = `spoolman-connect-${new Date().toISOString().slice(0,10)}.json`;
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (error) {
      exportStatus = backupError(error);
    } finally { busy = false; }
  }

  async function chooseBackup(event) {
    const file = event.currentTarget.files?.[0];
    event.currentTarget.value = '';
    if (!file || busy) return;
    backupPreview = null;
    backupText = '';
    backupFile = file.name;
    backupStatus = '';
    if (file.size > 8 * 1024 * 1024) {
      backupStatus = t('backupTooLarge');
      return;
    }
    busy = true;
    try {
      const stream = file.stream().pipeThrough(new CompressionStream('gzip'));
      const bytes = new Uint8Array(await new Response(stream).arrayBuffer());
      if (bytes.length > 700 * 1024) {
        backupStatus = t('backupTransferLimit');
        return;
      }
      backupText = bytes.toBase64();
      backupPreview = await inventory.backup('preview', {data:backupText});
    } catch (error) {
      backupStatus = backupError(error);
    } finally { busy = false; }
  }

  function clearBackup() {
    backupText = '';
    backupFile = '';
    backupPreview = null;
  }

  async function restore() {
    if (busy || !backupPreview) return;
    busy = true;
    backupStatus = '';
    try {
      if (!await confirmation.ask(t('backupConfirm'))) return;
      await inventory.backup('restore', {data:backupText, token:backupPreview.token});
      clearBackup();
      await load();
      backupStatus = t('backupRestored');
    } catch (error) {
      backupStatus = backupError(error);
      if (error.code === 'spoolman-connect/BACKUP_CHANGED') backupPreview = null;
    } finally { busy = false; }
  }
</script>

<ConfirmAction {host} bind:this={confirmation} />
<form class="preferences" onsubmit={apply}>
  {#if forbidden}
  {@render tablePreferences()}
  <p role="status">{status}</p>
  {:else}
  <fieldset {disabled}>
    <legend>{t('preferencesPrint')}</legend>
    <label class="toggle"><input type="checkbox" role="switch" bind:checked={form.confirm_spool_before_print} /> {t('preferencesPrintConfirm')}</label>
    <label class="toggle"><input type="checkbox" role="switch" bind:checked={form.preflight_material_warning} /> {t('preferencesPrintMaterial')}</label>
    <label class="toggle"><input type="checkbox" role="switch" bind:checked={form.preflight_spool_suggestions} /> {t('preferencesPrintSuggestions')}</label>
  </fieldset>
  {@render tablePreferences()}
  <fieldset {disabled}>
    <legend>{t('preferencesBooking')}</legend>
    <div class="columns">
      <label class="stack">{t('preferencesUnit')}
        <select bind:value={form.usage_unit}><option value="g">{t('unitGrams')}</option><option value="mm">{t('unitMillimetres')}</option></select>
      </label>
      <label class="stack">{t('preferencesHistoryRetention')}
        <select bind:value={form.history_retention}>
          {#each [30,90,180] as days (days)}<option value={String(days)}>{days} {t('preferencesDays')}</option>{/each}
          <option value="unlimited">{t('preferencesUnlimited')}</option>
        </select>
      </label>
    </div>
    <label class="toggle"><input type="checkbox" role="switch" bind:checked={form.retry_unconfirmed_bookings} /> {t('preferencesRetry')}</label>
    <p>{t('preferencesRetryHelp')}</p>
  </fieldset>
  <fieldset {disabled}>
    <legend>{t('view_statistics')}</legend>
    <div class="columns">
      <label class="stack">{t('statsRetention')}
        <select bind:value={form.statistics_retention}>
          {#each [30,90,365] as days (days)}<option value={String(days)}>{days} {t('preferencesDays')}</option>{/each}
          <option value="unlimited">{t('preferencesUnlimited')}</option>
        </select>
      </label>
      <label class="stack">{t('statsMode')}
        <select bind:value={form.statistics_mode}>
          <option value="visible">{t('statsVisible')}</option>
          <option value="hidden">{t('statsHideOnly')}</option>
          <option value="paused">{t('statsStopTracking')}</option>
        </select>
      </label>
    </div>
    {#if form.statistics_mode !== 'visible'}
      <p>{t(form.statistics_mode === 'paused' ? 'statsDisabledStoppedHelp' : 'statsDisabledHiddenHelp')}</p>
    {/if}
    <button class="reset" type="button" onclick={reset}>{t('statsReset')}</button>
  </fieldset>
  <fieldset>
    <legend>{t('preferencesLog')}</legend>
    <label class="toggle"><input type="checkbox" role="switch" {disabled} bind:checked={form.log_successful_bookings} /> {t('preferencesLogBookings')}</label>
    <label class="toggle"><input type="checkbox" role="switch" {disabled} bind:checked={form.log_unassigned_usage} /> {t('preferencesLogUnassigned')}</label>
    <details bind:open={logOpen}>
      <summary>{t('preferencesLogOpen')}</summary>
      {#if logOpen}<LogSettings {host} {inventory} />{/if}
    </details>
  </fieldset>
  <fieldset {disabled}>
    <legend>{t('backupTitle')}</legend>
    <p>{t('backupHelp')}</p>
    <div class="backup-block">
      <div class="backup-row">
        <div class="backup-copy">
          <strong>{t('backupManualTitle')}</strong>
          <p>{t('backupManualHelp')}</p>
        </div>
        <button type="button" class="primary" onclick={exportData}>{t('backupExport')}</button>
      </div>
      {#if exportStatus}<p role="status">{exportStatus}</p>{/if}
    </div>
    <div class="backup-block">
      <div class="backup-row">
        <div class="backup-copy">
          <strong>{t('backupRestoreTitle')}</strong>
          <p>{t('backupRestoreHelp')}</p>
        </div>
        <button type="button" onclick={() => filePicker?.click()}>{t('backupImport')}</button>
        <input type="file" hidden bind:this={filePicker} accept=".json,application/json" onchange={chooseBackup} />
      </div>
      {#if backupPreview}
        <div class="backup-preview">
          <strong>{backupFile}</strong>
          <dl>
            <div><dt>{t('backupRecords')}</dt><dd>{backupPreview.records}</dd></div>
            <div><dt>{t('backupMatched')}</dt><dd>{backupPreview.matched}</dd></div>
            <div><dt>{t('backupExisting')}</dt><dd>{backupPreview.existing}</dd></div>
            <div><dt>{t('backupPending')}</dt><dd>{backupPreview.pending}</dd></div>
          </dl>
          <div class="backup-actions">
            <button type="button" onclick={clearBackup}>{t('cancel')}</button>
            <button type="button" class="primary" onclick={restore}>{t('backupRestore')}</button>
          </div>
        </div>
      {/if}
      {#if backupStatus}<p role="status">{backupStatus}</p>{/if}
    </div>
    <div class="backup-block">
      <label class="toggle"><input type="checkbox" role="switch" bind:checked={form.backup_enabled} /> {t('backupAutomatic')}</label>
      {#if form.backup_enabled}
        <div class="columns">
          <label class="stack">{t('backupHours')}<input type="number" min="1" max="720" required bind:value={form.backup_hours} /></label>
          <label class="stack">{t('backupKeep')}<input type="number" min="1" max="100" required bind:value={form.backup_keep} /></label>
          <label class="stack">{t('backupFolder')}<input type="text" maxlength="1024" placeholder={t('backupFolderDefault')} bind:value={form.backup_folder} /></label>
        </div>
        <p>{t('backupFolderHelp')}</p>
      {/if}
    </div>
  </fieldset>
  <div class="form-actions">
    {#if status}<p role="status">{status}</p>{/if}
    <button class="primary" type="submit" disabled={disabled || !dirty}>{t('preferencesSave')}</button>
  </div>
  {/if}
</form>

<style>
  .preferences { display:grid; gap:1.55rem; padding:.3rem 0 1rem; }
  .backup-block { display:grid; gap:.7rem; }
  .backup-block + .backup-block { border-top:1px solid var(--border,#777); padding-top:.85rem; }
  .backup-row { display:flex; flex-wrap:wrap; align-items:center; gap:.55rem 1rem; }
  .backup-copy { flex:1 1 17rem; min-width:0; display:grid; gap:.2rem; }
  .backup-copy p { font-size:.9rem; }
  .backup-row button { margin-inline-start:auto; }
  .backup-actions { display:flex; flex-wrap:wrap; align-items:center; justify-content:flex-end; gap:.65rem; }
  .backup-preview { display:grid; gap:.6rem; padding:.8rem; border:1px solid var(--border,#777); border-radius:.4rem; overflow-wrap:anywhere; }
  .backup-preview dl { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,11rem),1fr)); gap:.65rem; margin:.2rem 0; }
  .backup-preview dd { margin:.25rem 0 0; font-weight:650; }
  fieldset { display:grid; min-width:0; gap:.65rem; margin:0; padding:.6rem 0 1.15rem;
    border:0; border-bottom:1px solid var(--border,#777); }
  legend { padding:0; font-size:1.05rem; font-weight:675; }
  label { min-width:0; }
  .columns { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,16rem),1fr)); gap:.8rem 1rem; }
  .stack { display:grid; gap:.35rem; }
  .toggle { display:flex; flex-direction:row-reverse; justify-content:space-between; align-items:center;
    gap:.85rem; min-height:2.55rem; padding:.25rem .4rem; border-radius:.35rem; }
  .toggle:hover { background:var(--muted,transparent); }
  .toggle + .toggle { margin-top:-.45rem; }
  select,button,input:not([type='checkbox']) { padding:.45rem .65rem; border:1px solid var(--border,#777); border-radius:.35rem; }
  input[role='switch'] { appearance:none; position:relative; flex:none; width:2.3rem; height:1.3rem; margin:0;
    border:1px solid var(--border,#777); border-radius:1rem; background:var(--muted,#555); cursor:pointer; }
  input[role='switch']::before { content:''; position:absolute; width:.82rem; height:.82rem; inset-block-start:.16rem;
    inset-inline-start:.18rem; border-radius:50%; background:var(--foreground,#eee); }
  input[role='switch']:checked { background:#f47e45; border-color:#f47e45; }
  input[role='switch']:checked::before { inset-inline-start:1.05rem; background:#211008; }
  input[role='switch']:focus-visible { outline:2px solid #f47e45; outline-offset:3px; }
  input[role='switch']:disabled { opacity:.5; cursor:default; }
  summary { cursor:pointer; width:fit-content; padding:.25rem 0; }
  p { margin:0; opacity:.8; }
  .reset { justify-self:start; }
  .form-actions { display:flex; align-items:center; justify-content:space-between; gap:.5rem; flex-wrap:wrap; }
  .form-actions .primary { margin-inline-start:auto; }
  .primary { background:#f47e45; color:#211008; border-color:#f47e45; }
  button:disabled { opacity:.5; }
</style>
