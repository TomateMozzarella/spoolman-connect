import { cp, mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import { compile, compileModule } from 'svelte/compiler';

const dir = new URL('./dist/ui/', import.meta.url);
await mkdir(dir, { recursive: true });
await cp(new URL('../module.yaml', import.meta.url), new URL('../module.yaml', dir));
await rm(new URL('PRUSA-CONNECT-LICENSE', dir), { force: true });
for (const [source, output] of [['ActionInfo.svelte', 'action-info.js'], ['JobUsage.svelte', 'job-usage.js'], ['UsageTable.svelte', 'usage-table.js'], ['TabStrip.svelte', 'tab-strip.js'], ['IconButton.svelte', 'icon-button.js'], ['SpoolSearch.svelte', 'spool-search.js'], ['SelectMenu.svelte', 'select-menu.js'], ['SpoolFilters.svelte', 'spool-filters.js'], ['SpoolOption.svelte', 'spool-option.js'], ['SpoolSummary.svelte', 'spool-summary.js'], ['SpoolIcon.svelte', 'spool-icon.js'], ['Page.svelte', 'page.js'], ['Preflight.svelte', 'preflight.js'], ['PrinterCard.svelte', 'printer-card.js'], ['PrintConfirmation.svelte', 'print-confirmation.js'], ['UsageStatistics.svelte', 'usage-statistics.js'], ['LogSettings.svelte', 'log-settings.js'], ['Preferences.svelte', 'preferences.js'], ['ConfirmAction.svelte', 'confirm-action.js']]) {
  const component = new URL(`./${source}`, import.meta.url);
  const { js, warnings } = compile(await readFile(component, 'utf8'), {
    filename: source, css: 'injected', generate: 'client',
  });
  if (warnings.length) throw new Error(warnings.map((warning) => warning.message).join('\n'));
  await writeFile(new URL(output, dir), js.code);
}
await cp(new URL('./filament.js', import.meta.url), new URL('filament.js', dir));
for (const name of ['job-usage-data.js', 'booking-groups.js']) await cp(new URL(name, import.meta.url), new URL(name, dir));
await cp(new URL('./index.js', import.meta.url), new URL('index.js', dir));
const personal = compileModule(await readFile(new URL('./personal-settings.svelte.js',import.meta.url),'utf8'),{filename:'personal-settings.svelte.js',generate:'client'});
if(personal.warnings.length) throw new Error(personal.warnings.map(w=>w.message).join('\n'));
await writeFile(new URL('personal-settings.js',dir),personal.js.code);
await cp(new URL('./inventory.js', import.meta.url), new URL('inventory.js', dir));
await cp(new URL('./read-pages.js', import.meta.url), new URL('read-pages.js', dir));
await cp(new URL('./print.js', import.meta.url), new URL('print.js', dir));
await cp(new URL('./locales/', import.meta.url), new URL('locales/', dir), { recursive: true });
const spoolPos = await readFile(new URL('./assets/spool-pos.svg', import.meta.url), 'utf8');
const spoolNeg = await readFile(new URL('./assets/spool-neg.svg', import.meta.url), 'utf8');
const prusaLicense = await readFile(new URL('../PRUSA-CONNECT-LICENSE', import.meta.url), 'utf8');
const notice = prusaLicense.trimEnd().split(/\r?\n/).map((line) => `// ${line}`).join('\n');
await writeFile(new URL('spool-art.js', dir),
  `${notice}\n\nexport const spoolPos = ${JSON.stringify(spoolPos)};\nexport const spoolNeg = ${JSON.stringify(spoolNeg)};\n`);
