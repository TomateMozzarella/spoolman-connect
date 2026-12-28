<script>
  import TabStrip from './tab-strip.js';
  import SelectMenu from './select-menu.js';
  import { onMount, tick } from 'svelte';
  import ConfirmAction from './confirm-action.js';
  import LogSettings from './log-settings.js';
  let settingsContent = $state();
  let {host, inventory, tablePreferences, printWarnings, setPrintWarnings, busy = $bindable(false)} = $props();
  const t = (key) => host.t(key);
  const defaults = {
    usage_unit:'g', history_retention:'90', statistics_retention:'365',
    statistics_mode:'visible', retry_unconfirmed_bookings:false, log_successful_bookings:true,
    log_unassigned_usage:true, confirm_spool_before_print:true, preflight_material_warning:true,
    preflight_spool_suggestions:true,
    backup_enabled:false, backup_hours:24, backup_keep:7,
  };
  let form = $state({...defaults});
  let saved = $state(null);
  let forbidden = $state(false);
  let status = $state('');
  let confirmation = $state();
  let logOpen = $state(false);
  let backupSource = $state(null);
  let backupPreview = $state(null);
  let backupFile = $state('');
  let backupStatus = $state('');
  let exportStatus = $state('');
  let exportStarted = $state(false);
  let restoreComplete = $state(false);
  let backupAction = $state('');
  let backupProgress = $state();
  let filePicker = $state();
  let disabled = $derived(!saved || busy);
  let section = $state('preferencesAppearance');
  const sections = ['preferencesAppearance','preferencesPrint','preferencesBooking','backupTitle','preferencesLog'];
  async function selectSection(item) {
    if (item === section) return;
    const direction = sections.indexOf(item) > sections.indexOf(section) ? 1 : -1;
    section = item;
    await tick();
    settingsContent.scrollTop = 0;
    if (!matchMedia('(prefers-reduced-motion: reduce)').matches) {
      settingsContent.getAnimations().forEach(animation => animation.cancel());
      settingsContent.animate([{opacity:0.6, transform:`translateX(${direction*18}px)`},{opacity:1,transform:'none'}],
        {duration:180,easing:'ease-out'});
    }
  }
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
      BACKUP_SCOPE:'backupScope', BACKUP_CHANGED:'backupChanged', BACKUP_PRINTING:'backupPrinting',
      BACKUP_LIMIT:'backupTooLarge', BACKUP_TRANSFER:'backupTransferFailed', BACKUP_BUSY:'backupBusy',
    }[error.code?.split('/').at(-1)];
    return t(key || 'backupFailed');
  }

  async function exportData() {
    if (busy) return;
    busy = true;
    exportStatus = '';
    exportStarted = false;
    backupAction = 'export';
    backupProgress = undefined;
    try {
      const archive = await inventory.downloadBackup((value) => backupProgress = value < 1 ? value : undefined);
      const stream = archive.stream().pipeThrough(new DecompressionStream('gzip'));
      const url = URL.createObjectURL(new Blob([await new Response(stream).arrayBuffer()], {type:'application/json'}));
      const link = document.createElement('a');
      link.href = url;
      link.download = `spoolman-connect-${new Date().toISOString().slice(0,10)}.json`;
      link.click();
      exportStarted = true;
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (error) {
      exportStatus = backupError(error);
    } finally { busy = false; backupAction = ''; }
  }

  async function chooseBackup(event) {
    const file = event.currentTarget.files?.[0];
    event.currentTarget.value = '';
    if (!file || busy) return;
    backupPreview = null;
    backupSource = null;
    backupFile = file.name;
    backupStatus = '';
    restoreComplete = false;
    if (file.size > 64 * 1024 * 1024) {
      backupStatus = t('backupTooLarge');
      return;
    }
    busy = true;
    backupAction = 'import';
    backupProgress = undefined;
    try {
      const stream = file.stream().pipeThrough(new CompressionStream('gzip'));
      const bytes = new Uint8Array(await new Response(stream).arrayBuffer());
      const source = await inventory.uploadBackup(bytes, (value) => backupProgress = value < 1 ? value : undefined);
      backupPreview = await inventory.backup('preview', source);
      backupSource = source;
    } catch (error) {
      backupStatus = backupError(error);
    } finally { busy = false; backupAction = ''; }
  }

  function clearBackup() {
    backupSource = null;
    backupFile = '';
    backupPreview = null;
  }

  async function restore() {
    if (busy || !backupPreview || !backupSource) return;
    busy = true;
    backupStatus = '';
    restoreComplete = false;
    try {
      if (!await confirmation.ask(t('backupConfirm'))) return;
      backupAction = 'restore';
      backupProgress = undefined;
      await inventory.backup('restore', {...backupSource, token:backupPreview.token});
      clearBackup();
      await load();
      restoreComplete = true;
    } catch (error) {
      backupStatus = backupError(error);
      if (['spoolman-connect/BACKUP_CHANGED','spoolman-connect/BACKUP_TRANSFER'].includes(error.code)) backupPreview = null;
    } finally { busy = false; backupAction = ''; }
  }
</script>

{#snippet backupResult(message, success)}
  {#if message}
    <p role="status" class:backup-success={success}>
      {#if success}
        <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor"
          stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <path d="m5 12 4 4L19 6" pathLength="1" />
        </svg>
      {/if}
      {message}
    </p>
  {/if}
{/snippet}

<ConfirmAction {host} bind:this={confirmation} />
<form class="preferences" onsubmit={apply}>
  {#if !forbidden}
    <TabStrip label={t('view_settings')} selected={section} onchange={selectSection}
      items={sections.map((id) => ({id, label:t(id)}))} />
  {/if}
  <div class="settings-content" bind:this={settingsContent}>
    {#if inventory.personal.error}<p role="alert">{t('personalSettingsFailed')}</p>{/if}
  {#if forbidden}
  {@render tablePreferences()}
  <p role="status">{status}</p>
  {:else}
  <div class:section-hidden={section !== 'preferencesAppearance'}>
    {@render tablePreferences()}
  </div>
  <fieldset class:section-hidden={section !== 'preferencesPrint'} {disabled}>
    <legend>{t('preferencesPrint')}</legend>
    <label class="toggle"><input type="checkbox" role="switch" bind:checked={form.confirm_spool_before_print} /> {t('preferencesPrintConfirm')}</label>
    <label class="toggle"><input type="checkbox" role="switch" bind:checked={form.preflight_material_warning} /> {t('preferencesPrintMaterial')}</label>
    <label class="toggle"><input type="checkbox" role="switch" bind:checked={form.preflight_spool_suggestions} /> {t('preferencesPrintSuggestions')}</label>
  </fieldset>
  <fieldset class:section-hidden={section !== 'preferencesPrint'}>
    <label class="toggle"><input type="checkbox" role="switch" checked={printWarnings}
      onchange={(event) => setPrintWarnings(event.currentTarget.checked)} /> {t('showPrintWarnings')}</label>
  </fieldset>
  <fieldset class:section-hidden={section !== 'preferencesBooking'} {disabled}>
    <legend>{t('preferencesBooking')}</legend>
    <div class="columns">
      <label class="stack">{t('preferencesUnit')}
        <SelectMenu label={t('preferencesUnit')} bind:value={form.usage_unit} {disabled}
          options={[{value:'g',label:t('unitGrams')},{value:'mm',label:t('unitMillimetres')}]} />
      </label>
      <label class="stack">{t('preferencesHistoryRetention')}
        <SelectMenu label={t('preferencesHistoryRetention')} bind:value={form.history_retention} {disabled}
          options={[...[30,90,180].map((days) => ({value:String(days),label:days + ' ' + t('preferencesDays')})),
          {value:'unlimited',label:t('preferencesUnlimited')} ]} />
      </label>
    </div>
    <label class="toggle"><input type="checkbox" role="switch" bind:checked={form.retry_unconfirmed_bookings} /> {t('preferencesRetry')}</label>
    <p>{t('preferencesRetryHelp')}</p>
  </fieldset>
  <fieldset class:section-hidden={section !== 'preferencesBooking'} {disabled}>
    <legend>{t('view_statistics')}</legend>
    <div class="columns">
      <label class="stack">{t('statsRetention')}
        <SelectMenu label={t('statsRetention')} bind:value={form.statistics_retention} {disabled}
          options={[...[30,90,365].map((days) => ({value:String(days),label:days + ' ' + t('preferencesDays')})),
          {value:'unlimited',label:t('preferencesUnlimited')} ]} />
      </label>
      <label class="stack">{t('statsMode')}
        <SelectMenu label={t('statsMode')} bind:value={form.statistics_mode} {disabled} options={[
          {value:'visible',label:t('statsVisible')},
          {value:'hidden',label:t('statsHideOnly')},
          {value:'paused',label:t('statsStopTracking')},
        ]} />
      </label>
    </div>
    {#if form.statistics_mode !== 'visible'}
      <p>{t(form.statistics_mode === 'paused' ? 'statsDisabledStoppedHelp' : 'statsDisabledHiddenHelp')}</p>
    {/if}
    <button class="reset" type="button" onclick={reset}>{t('statsReset')}</button>
  </fieldset>
  <fieldset class:section-hidden={section !== 'preferencesLog'}>
    <legend>{t('preferencesLog')}</legend>
    <label class="toggle"><input type="checkbox" role="switch" {disabled} bind:checked={form.log_successful_bookings} /> {t('preferencesLogBookings')}</label>
    <label class="toggle"><input type="checkbox" role="switch" {disabled} bind:checked={form.log_unassigned_usage} /> {t('preferencesLogUnassigned')}</label>
    <details bind:open={logOpen}>
      <summary>{t('preferencesLogOpen')}</summary>
      {#if logOpen}<LogSettings {host} {inventory} />{/if}
    </details>
  </fieldset>
  <fieldset class:section-hidden={section !== 'backupTitle'} {disabled}>
    <legend>{t('backupTitle')}</legend>
    <p>{t('backupHelp')}</p>
    <div class="backup-block">
      <div class="backup-row">
        <div class="backup-copy">
          <strong>{t('backupManualTitle')}</strong>
          <p>{t('backupManualHelp')}</p>
        </div>
        <button type="button" class="primary" onclick={exportData} aria-busy={backupAction === 'export'}>{t(backupAction === 'export' ? 'backupExporting' : 'backupExport')}</button>
      </div>
      {#if backupAction === 'export'}<progress max={1} value={backupProgress} aria-label={t('backupExporting')}></progress>{/if}
      {@render backupResult(exportStarted ? t('backupDownloadStarted') : exportStatus, exportStarted)}
    </div>
    <div class="backup-block">
      <div class="backup-row">
        <div class="backup-copy">
          <strong>{t('backupRestoreTitle')}</strong>
          <p>{t('backupRestoreHelp')}</p>
        </div>
        <button type="button" onclick={() => filePicker?.click()} aria-busy={backupAction === 'import'}>{t(backupAction === 'import' ? 'backupImporting' : 'backupImport')}</button>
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
            <button type="button" class="primary" onclick={restore} aria-busy={backupAction === 'restore'}>{t(backupAction === 'restore' ? 'backupRestoring' : 'backupRestore')}</button>
          </div>
        </div>
      {/if}
      {#if backupAction === 'import' || backupAction === 'restore'}
        <progress max={1} value={backupProgress} aria-label={t(backupAction === 'import' ? 'backupImporting' : 'backupRestoring')}></progress>
      {/if}
      {@render backupResult(restoreComplete ? t('backupRestored') : backupStatus, restoreComplete)}
    </div>
    <div class="backup-block">
      <label class="toggle"><input type="checkbox" role="switch" bind:checked={form.backup_enabled} /> {t('backupAutomatic')}</label>
      {#if form.backup_enabled}
        <div class="columns">
          <label class="stack">{t('backupHours')}<input type="number" min="1" max="720" required bind:value={form.backup_hours} /></label>
          <label class="stack">{t('backupKeep')}<input type="number" min="1" max="100" required bind:value={form.backup_keep} /></label>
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
  </div>
</form>

<style>
  .preferences { display:flex; flex-direction:column; min-height:0; gap:1.15rem; padding-top:.3rem; }
  .settings-content { display:grid; align-content:start; align-items:start; gap:1.55rem; min-height:0;
    overflow:auto; scrollbar-width:none; padding-bottom:1rem; }
  .section-hidden { display:none !important; }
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
  button,input:not([type='checkbox']) { padding:.45rem .65rem; border:1px solid var(--border,#777); border-radius:.5rem; }
  input[role='switch'] { appearance:none; position:relative; flex:none; width:2.3rem; height:1.3rem; margin:0;
    border:1px solid var(--border,#777); border-radius:1rem; background:var(--muted,#555); cursor:pointer; }
  input[role='switch']::before { content:''; position:absolute; width:.82rem; height:.82rem; inset-block-start:.16rem;
    inset-inline-start:.18rem; border-radius:50%; background:var(--foreground,#eee); }
  input[role='switch']:checked { background:#f47e45; border-color:#f47e45; }
  input[role='switch']:checked::before { inset-inline-start:1.05rem; background:#211008; }
  input[role='switch']:focus-visible { outline:2px solid #f47e45; outline-offset:3px; }
  @media (prefers-reduced-motion:no-preference) {
    input[role='switch'] { transition:background .16s ease, border-color .16s ease; }
    input[role='switch']::before { transition:inset-inline-start .18s ease, scale .14s ease; }
    input[role='switch']:active::before { scale:1.2 .88; }
  }
  .backup-block progress { display:block; appearance:none; width:100%; height:.45rem; border:0;
    background:var(--muted,#8883); border-radius:1rem; overflow:hidden; }
  .backup-block progress::-webkit-progress-bar { background:transparent; }
  .backup-block progress::-webkit-progress-value { background:var(--primary,#ef7c45); border-radius:1rem; }
  .backup-block progress::-moz-progress-bar { background:var(--primary,#ef7c45); border-radius:1rem; }
  .backup-block progress:indeterminate { background:linear-gradient(90deg,transparent 34%,var(--primary,#ef7c45) 34% 66%,transparent 66%) center / 100% 100% no-repeat var(--muted,#8883); }
  @media (prefers-reduced-motion:no-preference) {
    .backup-block progress:indeterminate { animation:backup-progress 1.25s ease-in-out infinite alternate; }
  }
  .backup-success { display:flex; align-items:center; gap:.4rem; }
  .backup-success svg { flex:none; color:var(--success-text,#65b895); }
  @media (prefers-reduced-motion:no-preference) {
    .backup-success path { stroke-dasharray:1; animation:backup-check .46s ease-out both; }
  }
  @keyframes backup-check { from { stroke-dashoffset:1; } to { stroke-dashoffset:0; } }
  @keyframes backup-progress { from { background-position: -12rem center; } to { background-position: 12rem center; } }
  input[role='switch']:disabled { opacity:.5; cursor:default; }
  summary { cursor:pointer; width:fit-content; padding:.25rem 0; }
  p { margin:0; opacity:.8; }
  .reset { justify-self:start; }
  .form-actions { display:flex; align-items:center; justify-content:space-between; gap:.5rem; flex-wrap:wrap; }
  .form-actions .primary { margin-inline-start:auto; }
  .primary { background:#f47e45; color:#211008; border-color:#f47e45; }
  button:disabled { opacity:.5; }
</style>
