import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../', import.meta.url));
const sdk = new URL('../.core/sdk/go.mod', import.meta.url);
const packagedCommit = new URL('../.core/sdk-source.txt', import.meta.url);
const tag = 'v0.1.0-beta.2';
const commit = 'a4af5a5716fef43b6393723687e0377282cac888';

if (!existsSync(new URL('../.core', import.meta.url))) {
  execFileSync('git', ['clone', '--depth', '1', '--branch', tag,
    'https://github.com/prusa3d/prusa-connect.git', '.core'], {cwd:root, stdio:'inherit'});
}

const installed = (existsSync(packagedCommit) ? readFileSync(packagedCommit, 'utf8') :
  execFileSync('git', ['-C', '.core', 'rev-parse', 'HEAD'], {cwd:root, encoding:'utf8'})).trim();
if (installed !== commit || !existsSync(sdk)) {
  throw new Error(`The .core checkout must contain the SDK at ${tag} (${commit}).`);
}
console.log(`Prusa Connect SDK ready at ${tag}.`);
