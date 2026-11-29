import { cp, mkdir, readFile, writeFile } from 'node:fs/promises';
import { compile } from 'svelte/compiler';

const dir = new URL('./dist/ui/', import.meta.url);
const component = new URL('./Page.svelte', import.meta.url);
const { js, warnings } = compile(await readFile(component, 'utf8'), {
  filename: 'Page.svelte',
  css: 'injected',
  generate: 'client',
});
if (warnings.length) throw new Error(warnings.map((w) => w.message).join('\n'));
await mkdir(dir, { recursive: true });
await cp(new URL('../module.yaml', import.meta.url), new URL('../module.yaml', dir));
await cp(new URL('../PRUSA-CONNECT-LICENSE', import.meta.url), new URL('PRUSA-CONNECT-LICENSE', dir));
await writeFile(new URL('page.js', dir), js.code);
await cp(new URL('./index.js', import.meta.url), new URL('index.js', dir));
await cp(new URL('./inventory.js', import.meta.url), new URL('inventory.js', dir));
await cp(new URL('./print.js', import.meta.url), new URL('print.js', dir));
await cp(new URL('./locales/', import.meta.url), new URL('locales/', dir), { recursive: true });
const spoolPos = await readFile(new URL('./assets/spool-pos.svg', import.meta.url), 'utf8');
const spoolNeg = await readFile(new URL('./assets/spool-neg.svg', import.meta.url), 'utf8');
await writeFile(new URL('spool-art.js', dir),
  `export const spoolPos = ${JSON.stringify(spoolPos)};\nexport const spoolNeg = ${JSON.stringify(spoolNeg)};\n`);
