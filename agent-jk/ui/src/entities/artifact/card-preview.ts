import { isMarkdown, isOffice, readArtifactText, type ArtifactRevision } from '../../shared/api/artifacts';
import { staticDocument } from '../../shared/artifacts/static-document';
import { renderMarkdown } from '../../shared/markdown/render';

export function previewKind(revision: ArtifactRevision) {
  const mime = revision.mime.split(';')[0];
  if (isMarkdown(revision)) return 'markdown';
  if (['image/png','image/jpeg','image/gif','image/webp'].includes(mime)) return 'image';
  if (mime === 'text/html' || mime === 'image/svg+xml') return 'document';
  if (mime === 'text/csv' || /\.csv$/i.test(revision.filename) && mime === 'text/plain') return 'csv';
  if (mime === 'application/pdf' || isOffice(revision.filename)) return 'page';
  return 'file';
}

// Keep a small, read-only excerpt of the first rows, including quoted cells.
export function csvExcerpt(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [], cell = '', quoted = false;
  function finishCell() {
    if (row.length < 5) row.push(cell.slice(0, 60));
    cell = '';
  }
  for (let i = 0; i < Math.min(text.length, 8192) && rows.length < 4; i++) {
    const character = text[i];
    if (character === '"') {
      if (quoted && text[i + 1] === '"') { cell += '"'; i++; }
      else if (quoted || !cell) quoted = !quoted;
      else cell += character;
    } else if (!quoted && character === ',') finishCell();
    else if (!quoted && (character === '\n' || character === '\r')) {
      if (character === '\r' && text[i + 1] === '\n') i++;
      finishCell(); rows.push(row); row = [];
    } else cell += character;
  }
  if ((cell || row.length) && rows.length < 4) { finishCell(); rows.push(row); }
  return rows;
}

type Preview = { kind: 'markdown' | 'document'; html: string } | { kind: 'csv'; rows: string[][] };
const cache = new Map<string, Preview>();

export function clearCardPreviews() { cache.clear(); }

export async function textCardPreview(id: string, revision: string, kind: 'markdown' | 'document' | 'csv', signal: AbortSignal): Promise<Preview> {
  const key = id + '/' + revision + '/' + kind;
  const cached = cache.get(key);
  if (cached) return cached;
  const text = await readArtifactText(id, revision, signal);
  let preview: Preview;
  if (kind === 'csv') preview = {kind, rows: csvExcerpt(text)};
  else if (kind === 'markdown') preview = {kind, html: renderMarkdown(text.slice(0, 2400), false)};
  else preview = {kind, html: staticDocument(text)};
  if (!signal.aborted && (preview.kind === 'csv' || preview.html.length <= 1024 * 1024)) {
    if (cache.size >= 16) cache.delete(cache.keys().next().value!);
    cache.set(key, preview);
  }
  return preview;
}
