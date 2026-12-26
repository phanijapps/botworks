// Collect notices from the platform-specific Go dependency closure and the
// installed frontend production dependency closure. Run after build/install.
import { execFileSync } from 'node:child_process';
import { readFileSync, readdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const repo = path.dirname(path.dirname(fileURLToPath(import.meta.url)));
const [output, desktopTags = ''] = process.argv.slice(2);
if (!output) {
  throw new Error('Usage: node scripts/collect-license-notices.mjs OUTPUT [DESKTOP_TAGS]');
}

const noticeName = /^(license|licence|copying|notice|copyright|patents|authors|unlicense)([._ -]|$)/i;
const sources = new Map();
const seen = new Set();

function addNoticeFiles(label, root, directory) {
  let count = 0;
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    if (!entry.isFile() || !noticeName.test(entry.name)) continue;
    const filename = path.join(directory, entry.name);
    const key = label + ':' + filename;
    if (seen.has(key)) continue;
    seen.add(key);
    const name = path.relative(root, filename).split(path.sep).join('/');
    const notices = sources.get(label) ?? [];
    notices.push(`--- ${name} ---\n${readFileSync(filename, 'utf8').trimEnd()}\n`);
    sources.set(label, notices);
    count++;
  }
  return count;
}

function walkNotices(label, root, directory) {
  const relative = path.relative(root, directory);
  if (relative === '..' || relative.startsWith('..' + path.sep) || path.isAbsolute(relative)) {
    throw new Error(`Dependency directory is outside its root: ${label}`);
  }
  for (let current = directory; ; current = path.dirname(current)) {
    addNoticeFiles(label, root, current);
    if (path.relative(root, current) === '') break;
  }
}

const goOptions = { cwd: path.join(repo, 'agent-jk'), encoding: 'utf8', env: { ...process.env, GOWORK: 'off' }, maxBuffer: 16 * 1024 * 1024 };
const goRoot = execFileSync('go', ['env', 'GOROOT'], goOptions).trim();
const goVersion = execFileSync('go', ['env', 'GOVERSION'], goOptions).trim();
const runtime = `Go runtime ${goVersion}`;
addNoticeFiles(runtime, goRoot, goRoot);
const format = '{{if .Module}}{{.Module.Path}}{{"\\t"}}{{.Module.Version}}{{"\\t"}}{{.Module.Dir}}{{"\\t"}}{{.Dir}}{{else if .Standard}}stdlib{{"\\t"}}{{.Dir}}{{end}}';
const builds = [
  [path.join(repo, 'agent-jk'), ['-tags', 'embedui'], ['.', './cmd/karta']],
  [path.join(repo, 'desktop'), desktopTags ? ['-tags', desktopTags] : [], ['.']],
];
for (const [cwd, tags, packages] of builds) {
  const dependencies = execFileSync('go', ['list', '-deps', ...tags, '-f', format, ...packages], { ...goOptions, cwd });
  for (const row of dependencies.split(/\r?\n/)) {
    if (!row) continue;
    const [name, version, root, directory] = row.split('\t');
    if (name === 'stdlib') {
      walkNotices(runtime, goRoot, version);
      continue;
    }
    if (name.startsWith('zbot/')) continue; // covered by the Botworks license
    const label = `Go: ${name} ${version}`.trimEnd();
    walkNotices(label, root, directory);
    if (!sources.has(label)) sources.set(label, []);
  }
}

// These two upstream submodules omit the root LICENSE-APACHE in the Go
// module ZIP. Preserve the identical license from their pinned source commits.
const upstreamLicense = readFileSync(path.join(repo, 'scripts', 'licenses', 'eino-ext-LICENSE-APACHE.txt'), 'utf8');
const omittedLicenses = new Map([
  ['Go: github.com/cloudwego/eino-ext/libs/acl/openai v0.1.17', '6dd3b2b7f8b7b23099cdca0c1cbf61bf1782cde9'],
  ['Go: github.com/cloudwego/eino-ext/components/model/openai v0.1.13', '0ebab92e14f26088411dbc440a1ebdc904ccd8a1'],
]);
for (const [label, revision] of omittedLicenses) {
  if (sources.get(label)?.length === 0) {
    sources.set(label, [`Copyright 2024, 2025 CloudWeGo Authors\nSource: https://github.com/cloudwego/eino-ext/blob/${revision}/LICENSE-APACHE\n${upstreamLicense}`]);
  }
}

const ui = path.join(repo, 'agent-jk', 'ui');
const pnpmArgs = ['--yes', 'pnpm@9.15.9', 'licenses', 'list', '--prod', '--json'];
const pnpmOptions = { cwd: ui, encoding: 'utf8', maxBuffer: 16 * 1024 * 1024 };
const uiInventory = process.platform === 'win32'
  ? execFileSync('cmd.exe', ['/d', '/s', '/c', 'npx.cmd ' + pnpmArgs.join(' ')], pnpmOptions)
  : execFileSync('npx', pnpmArgs, pnpmOptions);
const inventory = JSON.parse(uiInventory.replace(/^\uFEFF/, ''));
for (const entries of Object.values(inventory)) {
  for (const entry of entries) {
    for (const directory of entry.paths) {
      const metadata = JSON.parse(readFileSync(path.join(directory, 'package.json'), 'utf8'));
      const label = `npm: ${metadata.name} ${metadata.version}`;
      addNoticeFiles(label, directory, directory);
      if (!sources.has(label)) {
        // Some production-closure packages ship only their declared license
        // and author metadata (e.g. Svelte compiler helpers). Preserve those
        // declarations without inventing an upstream copyright notice.
        const declared = metadata.license ?? entry.license;
        const metadataNotice = `Declared license: ${declared}\nAuthor: ${JSON.stringify(metadata.author ?? entry.author ?? '')}\nRepository: ${JSON.stringify(metadata.repository ?? '')}\n`;
        // The upstream package declares the standard MIT terms but did not
        // include a separate license file. Include the terms without assigning
        // a copyright holder that upstream did not specify.
        const mit = readFileSync(path.join(repo, 'LICENSE'), 'utf8');
        sources.set(label, [declared === 'MIT' ? metadataNotice + '\n' + mit.slice(mit.indexOf('Permission is hereby granted')) : metadataNotice]);
      }
    }
  }
}

const fonts = path.join(repo, 'agent-jk', 'ui', 'public', 'fonts');
for (const entry of readdirSync(fonts).filter(name => name.endsWith('-LICENSE.txt'))) {
  sources.set(`Font: ${entry.slice(0, -'-LICENSE.txt'.length)}`, [readFileSync(path.join(fonts, entry), 'utf8').trimEnd() + '\n']);
}

sources.set('Data: models.dev catalog', [
  'Source license: https://github.com/anomalyco/models.dev/blob/8a9d20dad1648b1f433529d46389b699915b78aa/LICENSE\n' +
    readFileSync(path.join(repo, 'scripts', 'licenses', 'models.dev-LICENSE.txt'), 'utf8'),
]);

const missing = [...sources.entries()].filter(([, files]) => files.length === 0).map(([label]) => label);
if (missing.length > 0) throw new Error(`No license notice was found for linked dependencies: ${missing.join(', ')}`);
const notices = [...sources.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([label, files]) => {
  return `\n=== ${label} ===\n\n${files.join('\n')}`;
});
writeFileSync(output, 'Botworks third-party dependency notices\n' + notices.join('\n'), 'utf8');
console.log(`Collected notices for ${sources.size} dependencies into ${output}`);
