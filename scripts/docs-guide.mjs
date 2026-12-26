#!/usr/bin/env node
// scripts/docs-guide.mjs — the documentation guide an agent is handed at the
// start of a session, and the search it can run on demand. Both read
// docs/index.json, which `task docs:index` generates from every file's
// frontmatter — so what this prints is never staler than the tree.
//
//   node scripts/docs-guide.mjs                       the guide (a Codex SessionStart hook runs exactly this)
//   node scripts/docs-guide.mjs search <words>…       records whose title, summary, tags or area match every word
//   echo '{"cwd":"/path/to/repo", …}' | node scripts/docs-guide.mjs
//                                                     the same guide, the repository found from the hook's cwd
//
// The guide is short on purpose: where to look and how to ask — never the docs.
import fs from 'node:fs';
import path from 'node:path';

const NARRATIVES = ['product', 'architecture', 'development', 'ux', 'testing', 'release', 'reference'];
// The narratives each area leads with, in order; the rest follow by path.
const LEADS = {
  product: ['product.md', 'product-sense.md', 'privacy.md'],
  architecture: ['solution.md', 'technical.md', 'security.md'],
  development: ['go_lang.md', 'svelte.md', 'wails.md'],
  ux: ['ux.md'], testing: ['testing.md', 'reliability.md'], release: ['release.md'], reference: ['contracts.md', 'index.md'],
};
const leadRank = (r) => {
  const i = (LEADS[r.area] || []).indexOf(r.path.split('/').pop());
  return i < 0 ? 99 : i;
};
const here = path.dirname(new URL(import.meta.url).pathname);

function findRoot(start) {
  let dir = start;
  for (;;) {
    if (fs.existsSync(path.join(dir, 'docs', 'index.json'))) return dir;
    const parent = path.dirname(dir);
    if (parent === dir) return null;
    dir = parent;
  }
}

function load(root) {
  const index = path.join(root, 'docs', 'index.json');
  if (!fs.existsSync(index)) return null;
  return JSON.parse(fs.readFileSync(index, 'utf8'));
}

function guide(root, records) {
  const rel = (p) => path.relative(process.cwd(), path.join(root, p)).replace(/\\/g, '/') || '.';
  const out = [];
  out.push('# Documentation map');
  out.push('');
  out.push(`This repository's documentation is under \`docs/\` (and \`openspec/\`), every file carrying a fixed frontmatter — id, title, type, area, status, summary, tags. The whole map is \`${rel('docs/index.json')}\` (\`${rel('docs/index.md')}\` to read it as a page).`);
  out.push('');
  out.push('**Before changing an area, read its narrative** — it is the current truth, kept by the gates:');
  for (const area of NARRATIVES) {
    const n = records.filter((r) => r.area === area && r.type === 'narrative').sort((a, b) => leadRank(a) - leadRank(b) || a.path.localeCompare(b.path));
    if (!n.length) continue;
    out.push(`- **${area}**: ` + n.map((r) => `\`${rel(r.path)}\`${r.summary ? ` — ${r.summary.replace(/\.$/, '')}` : ''}`).join('; '));
  }
  out.push('');
  out.push('**Rules are one per file** under each area\'s `rules/`. The repository cites them by number ("rule 6.2"); every number resolves through `' + rel('docs/rules-index.md') + `'.`);
  out.push('');
  out.push('**Durable decisions** are ADRs under `' + rel('docs/architecture/decisions/adr') + '`; living design documents (proposals, plans, records) under `' + rel('docs/architecture/design') + '`; change history under `openspec/changes/`.');
  out.push('');
  out.push('**To find anything else, search the index** — it matches title, summary, tags and area, and prints each match with its path:');
  out.push('');
  out.push('    node ' + rel('scripts/docs-guide.mjs') + ' search <words>');
  out.push('');
  out.push('Then read the file. Prefer a record whose `status` is `active`; an `archived` or `superseded` one is history.');
  return out.join('\n') + '\n';
}

// Metadata first — title, summary, tags, area, type. When that finds fewer than
// five records, the words are looked for in the bodies of the files themselves,
// and those hits are marked as found in the text.
function search(root, records, words) {
  const needles = words.map((w) => w.toLowerCase()).filter(Boolean);
  if (!needles.length) return '';
  const meta = (r) => [r.title, r.summary, r.area, r.type, ...(r.tags || [])].join(' ').toLowerCase();
  const hits = records.filter((r) => needles.every((n) => meta(r).includes(n)));
  const inText = new Set();
  if (hits.length < 5) {
    for (const r of records) {
      if (hits.includes(r)) continue;
      let body = '';
      try { body = fs.readFileSync(path.join(root, r.path), 'utf8').toLowerCase(); } catch { continue; }
      if (needles.every((n) => body.includes(n))) { hits.push(r); inText.add(r.path); }
    }
  }
  const byPath = (a, b) => a.path.localeCompare(b.path);
  const order = { narrative: 0, rule: 1, adr: 2, reference: 3, design: 4, spec: 5, change: 6 };
  hits.sort((a, b) => inText.has(a.path) - inText.has(b.path) || (order[a.type] ?? 9) - (order[b.type] ?? 9) || byPath(a, b));
  const out = [`${hits.length} match${hits.length === 1 ? '' : 'es'} for: ${words.join(' ')}`];
  for (const r of hits.slice(0, 25)) out.push(`${r.path}  [${r.type}${r.status !== 'active' ? `, ${r.status}` : ''}${r.rule_id ? `, rule ${r.rule_id}` : ''}]${inText.has(r.path) ? ' (in the text)' : ''}  ${r.title} — ${r.summary || ''}`);
  if (hits.length > 25) out.push(`… and ${hits.length - 25} more; narrow the words.`);
  return out.join('\n') + '\n';
}

async function main() {
  const args = process.argv.slice(2);
  let cwd = process.cwd();
  // A hook hands one JSON object on stdin, its `cwd` naming where the session runs;
  // a person's terminal has no stdin to read.
  if (!process.stdin.isTTY) {
    let data = '';
    for await (const chunk of process.stdin) data += chunk;
    try { cwd = JSON.parse(data).cwd || cwd; } catch { /* not a hook's JSON: the script's own directory is the fallback */ }
  }
  const root = findRoot(cwd) || findRoot(here);
  const records = root && load(root);
  if (!records) { process.stderr.write('docs-guide: docs/index.json not found — run `task docs:index`\n'); process.exit(1); }
  if (args[0] === 'search') {
    const text = search(root, records, args.slice(1));
    if (!text) { process.stderr.write('usage: node scripts/docs-guide.mjs search <words>\n'); process.exit(2); }
    process.stdout.write(text);
    return;
  }
  process.stdout.write(guide(root, records));
}
main();
