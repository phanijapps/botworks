#!/usr/bin/env node
// scripts/docs.mjs — the docs frontmatter gate and index generator.
//
// Every Markdown file under docs/ and openspec/ opens with a fixed YAML
// frontmatter block, so a person, an agent or a search box can answer "what
// is there and where" from the metadata alone:
//
//   ---
//   id: docs.architecture.rules.rule_01   # the path with slashes as dots
//   title: The five kinds of unit
//   type: rule                            # narrative|rule|adr|design|reference|spec|change|index|note|capture
//   area: architecture                    # product|architecture|development|ux|testing|release|reference|openspec
//   status: active                        # active|draft|superseded|archived
//   summary: What this file answers, in one line — the search snippet.
//   tags: [boundaries, shards]            # from docs/tags.yaml only
//   updated: 2026-12-23
//   related: [docs.architecture.technical] # ids, not paths — they survive a move
//   rule_id: "6.1"                        # rules only: the number the constitution cites
//   legacy_path: docs/ENGINEERING_RULES.md # optional: where a moved file came from
//   superseded_by: []                      # optional
//   ---
//
// The id is the file's path with its slashes as dots (extension dropped), so
// it is deterministic and checkable; moving a file is therefore an id change,
// and the checker makes every `related` that pointed at it be fixed.
//
//   check     every file complies; every link resolves; rule numbering is
//             contiguous; the generated indexes are current. Exit 1 on any.
//   index     regenerates docs/index.md, docs/rules-index.md, docs/index.json.
//   relink    FILE OLDPATH — rewrites FILE's relative links for its move.
//   selftest  builds a small tree, plants five defects, asserts each fails.
import fs from 'node:fs';
import path from 'node:path';

const TYPES = ['narrative', 'rule', 'adr', 'design', 'reference', 'spec', 'change', 'index', 'note', 'capture'];
const AREAS = ['product', 'architecture', 'development', 'ux', 'testing', 'release', 'reference', 'openspec'];
const STATUS = ['active', 'draft', 'superseded', 'archived'];
const REQUIRED = ['id', 'title', 'type', 'area', 'status', 'summary', 'tags', 'updated'];
const ROOTS = ['docs', 'openspec'];
const GENERATED = ['docs/index.md', 'docs/rules-index.md', 'docs/index.json'];

const fail = (msg) => { console.error(`docs: ${msg}`); process.exitCode = 1; };

function walk(root, dir, out = []) {
  for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
    if (ent.name === 'node_modules' || ent.name === '.git') continue;
    const p = path.join(dir, ent.name);
    if (ent.isDirectory()) walk(root, p, out);
    else if (ent.isFile() && p.endsWith('.md')) out.push(path.relative(root, p));
  }
  return out.sort();
}

// The frontmatter is deliberately flat: `key: value`, `key: [a, b]`, one line each.
function parseFrontmatter(text, file) {
  const problems = [];
  if (!text.startsWith('---\n')) return { meta: {}, problems: [`${file}: no frontmatter block`] };
  const end = text.indexOf('\n---\n', 4);
  if (end < 0) return { meta: {}, problems: [`${file}: unterminated frontmatter block`] };
  const meta = {};
  for (const line of text.slice(4, end).split('\n')) {
    if (!line.trim() || line.trim().startsWith('#')) continue;
    const m = /^([A-Za-z][A-Za-z0-9_-]*):\s*(.*)$/.exec(line);
    if (!m) { problems.push(`${file}: frontmatter line is not \`key: value\`: ${line}`); continue; }
    let v = m[2].trim();
    if (v.startsWith('[') && v.endsWith(']')) {
      v = v.slice(1, -1).split(',').map((s) => unquote(s.trim())).filter(Boolean);
    } else v = unquote(v);
    meta[m[1]] = v;
  }
  return { meta, problems };
}
const unquote = (s) => (s.length >= 2 && /^(["']).*\1$/.test(s) ? s.slice(1, -1) : s);
const expectedId = (file) => file.replace(/\\/g, '/').replace(/\.md$/, '').replace(/\//g, '.');
const fmtDate = (d) => d.toISOString().slice(0, 10);

function loadTags(root) {
  const p = path.join(root, 'docs/tags.yaml');
  if (!fs.existsSync(p)) return null;
  return fs.readFileSync(p, 'utf8').split('\n').map((l) => /^\s*-\s+(\S+)/.exec(l)?.[1]).filter(Boolean);
}

function checkTree(root) {
  const tags = loadTags(root);
  if (!tags) fail('docs/tags.yaml is missing — the tag vocabulary');
  const records = [];
  for (const r of ROOTS) {
    const dir = path.join(root, r);
    // walk returns paths relative to the repository root — the file's id is derived from them.
    if (fs.existsSync(dir)) for (const f of walk(root, dir)) records.push({ file: f, ...parseFrontmatter(fs.readFileSync(path.join(root, f), 'utf8'), f) });
  }
  const ids = new Map();
  for (const rec of records) if (rec.meta.id) ids.set(rec.meta.id, rec.file);
  // 1. The block itself.
  for (const rec of records) {
    for (const p of rec.problems) fail(p);
    for (const k of REQUIRED) if (rec.meta[k] === undefined || rec.meta[k] === '') fail(`${rec.file}: frontmatter lacks ${k}`);
    if (!rec.meta.type) continue;
    if (!TYPES.includes(rec.meta.type)) fail(`${rec.file}: type ${rec.meta.type} is not one of ${TYPES.join('|')}`);
    if (!AREAS.includes(rec.meta.area)) fail(`${rec.file}: area ${rec.meta.area} is not one of ${AREAS.join('|')}`);
    if (!STATUS.includes(rec.meta.status)) fail(`${rec.file}: status ${rec.meta.status} is not one of ${STATUS.join('|')}`);
    if (rec.meta.id !== expectedId(rec.file)) fail(`${rec.file}: id ${rec.meta.id} should be ${expectedId(rec.file)} (the path, dots for slashes)`);
    if (!/^\d{4}-\d{2}-\d{2}$/.test(String(rec.meta.updated))) fail(`${rec.file}: updated must be YYYY-MM-DD`);
    const t = rec.meta.tags;
    if (!Array.isArray(t) || t.length === 0) fail(`${rec.file}: tags must be a non-empty list`);
    else for (const tag of t) if (tags && !tags.includes(tag)) fail(`${rec.file}: tag ${tag} is not in docs/tags.yaml`);
    if (rec.meta.type === 'rule' && !rec.meta.rule_id) fail(`${rec.file}: a rule carries rule_id`);
  }
  // 2. References by id.
  for (const rec of records) {
    for (const key of ['related', 'superseded_by']) {
      const v = rec.meta[key];
      if (v === undefined) continue;
      for (const id of Array.isArray(v) ? v : [v]) if (!ids.has(id)) fail(`${rec.file}: ${key} names ${id}, which does not exist`);
    }
  }
  // 3. Relative links.
  for (const rec of records) {
    const text = fs.readFileSync(path.join(root, rec.file), 'utf8');
    for (const m of text.matchAll(/\]\(([^)\s]+)\)/g)) {
      let t = m[1];
      // an absolute path in angle brackets (a reference into a sibling checkout) is not a repository link
      if (/^(https?:|mailto:|#|<|\/)/.test(t)) continue;
      t = t.split('#')[0];
      if (!t) continue;
      const abs = path.resolve(path.dirname(path.join(root, rec.file)), t);
      if (!fs.existsSync(abs)) fail(`${rec.file}: link to ${t} does not resolve`);
    }
  }
  // 4. Rule numbering is contiguous from 01 within every rules/ folder.
  const ruleDirs = new Map();
  for (const rec of records) if (/\/rules\/rule_\d+\.md$/.test(rec.file)) ruleDirs.set(path.dirname(rec.file), (ruleDirs.get(path.dirname(rec.file)) ?? []).concat(rec.file));
  for (const [dir, files] of ruleDirs) {
    const nums = files.map((f) => Number(/rule_(\d+)\.md$/.exec(f)[1])).sort((a, b) => a - b);
    nums.forEach((n, i) => { if (n !== i + 1) fail(`${dir}: rule numbering is not contiguous (${files.join(', ')})`); });
  }
  // 5. The generated files are current.
  const gen = generate(records);
  for (const g of GENERATED) {
    const p = path.join(root, g);
    if (!fs.existsSync(p)) { fail(`${g} is missing — run \`task docs:index\``); continue; }
    if (fs.readFileSync(p, 'utf8') !== gen[g]) fail(`${g} is stale — run \`task docs:index\``);
  }
  return records;
}

function generate(records) {
  const sorted = records.filter((r) => r.meta.id && !GENERATED.includes(r.file)).sort((a, b) => a.file.localeCompare(b.file));
  const updated = sorted.map((r) => String(r.meta.updated)).sort().pop() || '1970-01-01';
  const fm = (id, title, type, area, summary) => `---\nid: ${id}\ntitle: ${title}\ntype: ${type}\narea: ${area}\nstatus: active\nsummary: ${summary}\ntags: [reference]\nupdated: ${updated}\n---\n`;
  const out = {};
  // index.md — by area, narratives first.
  let md = fm('docs.index', 'Documentation index', 'index', 'reference', 'Every document under docs/ and openspec/, by area, with one line each — generated from the frontmatter, never edited by hand.') +
    '# Documentation index\n\nGenerated by `task docs:index` from each file\'s frontmatter; `docs/index.json` holds the same records for search. Rule numbers cite the constitution\'s series — see [the rules index](rules-index.md).\n';
  for (const area of AREAS) {
    const inArea = sorted.filter((r) => r.meta.area === area);
    if (!inArea.length) continue;
    md += `\n## ${area}\n`;
    const order = { narrative: 0, reference: 1, rule: 2, adr: 3, design: 4, spec: 5, change: 6, note: 7, capture: 8 };
    for (const r of [...inArea].sort((a, b) => (order[a.meta.type] ?? 9) - (order[b.meta.type] ?? 9) || a.file.localeCompare(b.file))) {
      const rel = path.relative('docs', r.file).replace(/\\/g, '/');
      const rid = r.meta.rule_id ? ` (${r.meta.rule_id})` : '';
      md += `- [${r.meta.title}${rid}](${rel}) — ${r.meta.summary}${r.meta.status !== 'active' ? ` _${r.meta.status}_` : ''}\n`;
    }
  }
  out['docs/index.md'] = md;
  // rules-index.md — the constitution's citations to their files.
  const rules = sorted.filter((r) => r.meta.type === 'rule').sort((a, b) => String(a.meta.rule_id).localeCompare(String(b.meta.rule_id), undefined, { numeric: true }));
  let ri = fm('docs.rules-index', 'Rules index', 'index', 'reference', 'Every rule number the repository cites, and the file that now holds it.') +
    '# Rules index\n\nThe repository cites rules by number (`rule 6.1`, `rules 2.2`). Each number lives on its rule file as `rule_id`; this table is generated from those. Generated by `task docs:index`.\n\n| Rule | Title | File |\n|---|---|---|\n';
  for (const r of rules) ri += `| ${r.meta.rule_id} | ${r.meta.title} | [${path.relative('docs', r.file).replace(/\\/g, '/')}](${path.relative('docs', r.file).replace(/\\/g, '/')}) |\n`;
  out['docs/rules-index.md'] = ri;
  out['docs/index.json'] = JSON.stringify(sorted.map((r) => ({ id: r.meta.id, path: r.file, title: r.meta.title, type: r.meta.type, area: r.meta.area, status: r.meta.status, summary: r.meta.summary, tags: r.meta.tags, updated: r.meta.updated, ...(r.meta.related ? { related: r.meta.related } : {}), ...(r.meta.rule_id ? { rule_id: r.meta.rule_id } : {}), ...(r.meta.legacy_path ? { legacy_path: r.meta.legacy_path } : {}) })), null, 2) + '\n';
  return out;
}

function relink(root, file, oldPath) {
  const text = fs.readFileSync(path.join(root, file), 'utf8');
  const oldDir = path.dirname(path.join(root, oldPath)), newDir = path.dirname(path.join(root, file));
  const out = text.replace(/\]\(([^)\s]+)\)/g, (whole, t) => {
    if (/^(https?:|mailto:|#)/.test(t)) return whole;
    const [p, anchor] = t.split('#');
    const abs = path.resolve(oldDir, p);
    if (!fs.existsSync(abs)) return whole; // an already-broken link is the checker's to report
    const rel = path.relative(newDir, abs).replace(/\\/g, '/') || '.';
    return `](${rel}${anchor ? `#${anchor}` : ''})`;
  });
  fs.writeFileSync(path.join(root, file), out);
}

function selftest() {
  const os = osTmp();
  const root = fs.mkdtempSync(path.join(os, 'docs-selftest-'));
  fs.mkdirSync(path.join(root, 'docs/product/rules'), { recursive: true });
  fs.writeFileSync(path.join(root, 'docs/tags.yaml'), '- product\n- rules\n- reference\n');
  const good = (id, type, extra = '') => `---\nid: ${id}\ntitle: T\ntype: ${type}\narea: product\nstatus: active\nsummary: s\ntags: [product]\nupdated: 2026-12-23\n${extra}---\n# T\n`;
  const baseline = { 'docs/product/product.md': good('docs.product.product', 'narrative', 'related: [docs.product.rules.rule_01]\n'), 'docs/product/rules/rule_01.md': good('docs.product.rules.rule_01', 'rule', 'rule_id: "9.1"\n') };
  let files = { ...baseline };
  // The tree on disk is exactly `files`: what a plant removed is removed.
  const write = () => { fs.rmSync(path.join(root, 'docs/product/rules/rule_03.md'), { force: true }); for (const [f, t] of Object.entries(files)) { fs.mkdirSync(path.dirname(path.join(root, f)), { recursive: true }); fs.writeFileSync(path.join(root, f), t); } };
  const run = () => { const before = process.exitCode; process.exitCode = 0; const errs = []; const orig = console.error; console.error = (m) => errs.push(m); checkTree(root); console.error = orig; process.exitCode = before; return errs; };
  write(); run(); const gen = generate(checkTreeSilent(root));
  for (const g of GENERATED) { fs.mkdirSync(path.dirname(path.join(root, g)), { recursive: true }); fs.writeFileSync(path.join(root, g), gen[g]); }
  const ok = run();
  if (ok.length) { fail(`selftest: the clean tree should pass, got:\n  ${ok.join('\n  ')}`); fs.rmSync(root, { recursive: true, force: true }); process.exit(1); }
  const plants = [
    ['no frontmatter', () => { files['docs/product/product.md'] = '# T\n'; }],
    ['a tag outside the vocabulary', () => { files['docs/product/product.md'] = good('docs.product.product', 'narrative').replace('tags: [product]', 'tags: [misc]'); }],
    ['a related id that does not exist', () => { files['docs/product/product.md'] = good('docs.product.product', 'narrative', 'related: [docs.nope]\n'); }],
    ['a gap in rule numbering', () => { files['docs/product/rules/rule_03.md'] = good('docs.product.rules.rule_03', 'rule', 'rule_id: "9.3"\n'); }],
    ['a stale index', () => { fs.appendFileSync(path.join(root, 'docs/index.md'), 'stale\n'); }],
    ['a broken relative link', () => { files['docs/product/product.md'] = good('docs.product.product', 'narrative') + '[x](nowhere.md)\n'; }],
  ];
  for (const [name, plant] of plants) {
    files = { ...baseline }; // every plant starts from the clean tree
    plant(); write();
    const saved = fs.existsSync(path.join(root, 'docs/index.md')) ? fs.readFileSync(path.join(root, 'docs/index.md'), 'utf8') : null;
    if (name !== 'a stale index') { fs.writeFileSync(path.join(root, 'docs/index.md'), gen['docs/index.md']); fs.writeFileSync(path.join(root, 'docs/rules-index.md'), gen['docs/rules-index.md']); fs.writeFileSync(path.join(root, 'docs/index.json'), gen['docs/index.json']); }
    else if (saved) fs.writeFileSync(path.join(root, 'docs/index.md'), saved);
    const errs = run();
    if (!errs.length) { fail(`selftest: the plant "${name}" passed the check`); process.failedPlants = true; }
    else console.log(`docs: selftest: "${name}" fails as it must (${errs[0].replace(/^docs: /, '').slice(0, 90)})`);
  }
  fs.rmSync(root, { recursive: true, force: true });
  // A plant's failure is the check's exit code, not the self-test's: only a plant
  // that PASSED, or a clean tree that failed, leaves this non-zero.
  process.exitCode = process.exitCode === 2 ? 2 : (process.failedPlants ? 1 : 0);
}
// checkTree without touching exitCode or stderr, for generating from a clean tree.
function checkTreeSilent(root) { const orig = process.exitCode; process.exitCode = 0; const errs = []; const o = console.error; console.error = (m) => errs.push(m); const r = checkTree(root); console.error = o; process.exitCode = orig; return r; }
const osTmp = () => process.env.TMPDIR || '/tmp';

const [cmd, a, b] = process.argv.slice(2);
const root = path.resolve(new URL('.', import.meta.url).pathname, '..');
if (cmd === 'check') { const r = checkTree(root); console.log(`docs: ${r.length} files checked${process.exitCode ? ' — FAILED' : ' — ok'}`); }
else if (cmd === 'index') { const r = checkTreeSilent(root); const gen = generate(r); for (const [g, t] of Object.entries(gen)) fs.writeFileSync(path.join(root, g), t); console.log(`docs: index regenerated (${r.length} files)`); }
else if (cmd === 'relink') relink(root, a, b);
else if (cmd === 'selftest') selftest();
else { console.error('usage: node scripts/docs.mjs check|index|relink <file> <oldpath>|selftest'); process.exitCode = 2; }
