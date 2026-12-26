import type { AgentSurface } from '../../api/client';

import type { components } from '../../api/schema';
import { isVisual } from './visual-data';

type SurfaceComponent = components['schemas']['SurfaceComponent'];
const supported = new Set(['Summary', 'Metrics', 'Table', 'Timeline', 'Sources']);
const visuals = new Set(['Chart', 'Image', 'Sticker']);

export function resultBlocks(card: AgentSurface, preview = false): SurfaceComponent[] {
  if (card?.message?.version !== '1.0') return [];
  const catalog = card.message.createSurface?.catalogId;
  const visualCatalog = catalog === 'https://karta.local/ui/catalog/v2';
  if (!visualCatalog && catalog !== 'https://karta.local/ui/catalog/v1') return [];
  if (!preview && visualCatalog && !/^msg-[A-Za-z0-9-]{1,64}$/.test(card.message.createSurface.surfaceId)) return [];
  const pieces = card.message.createSurface.components;
  if (!Array.isArray(pieces) || pieces.length < 2 || pieces.length > 9) return [];
  if (pieces.some((piece) => !piece || typeof piece.id !== 'string') ||
      new Set(pieces.map((piece) => piece.id)).size !== pieces.length) return [];
  const root = pieces.find((piece) => piece.id === 'root');
  if (root?.component !== 'Column' || !Array.isArray(root.children) || root.children.length !== pieces.length - 1 ||
      new Set(root.children).size !== root.children.length) return [];
  const ordered: SurfaceComponent[] = [];
  for (const id of root.children) {
    const block = pieces.find((piece) => piece.id === id);
    if (!block || block.children !== undefined ||
        typeof block.title !== 'string' || !block.title || block.title.length > 100 ||
        (block.text !== undefined && (typeof block.text !== 'string' || block.text.length > 1200))) return [];
    if (visuals.has(block.component)) {
      if (!visualCatalog || !isVisual(block) || (block.component === 'Image' && !/^block-[1-8]$/.test(block.id))) return [];
      ordered.push(block);
      continue;
    }
    if (!supported.has(block.component)) return [];
    if (block.component !== 'Summary') {
      const columns = block.columns;
      if (!Array.isArray(columns) || columns.length < 1 || columns.length > 6 ||
          columns.some((column) => typeof column !== 'string' || !column || column.length > 80) ||
          !Array.isArray(block.rows) || block.rows.length < 1 || block.rows.length > 24 ||
          block.rows.some((row) => !Array.isArray(row) || row.length !== columns.length ||
            row.some((value) => typeof value !== 'string' || value.length > 400))) return [];
    } else if (!block.text) {
      return [];
    }
    ordered.push(block);
  }
  return ordered;
}

export function resultTitle(surface: AgentSurface): string {
  return resultBlocks(surface)[0]?.title || 'Generated result';
}

/** Export the saved, declarative card. The exported data carries no executable markup. */
export function resultText(surface: AgentSurface): string {
  return resultBlocks(surface).map(block => [
    block.title,
    block.text,
    Array.isArray(block.columns) ? block.columns.join(' | ') : '',
    ...(Array.isArray(block.rows) ? block.rows.filter(Array.isArray).map(row => row.join(' | ')) : []),
    ...(block.chart?.series ?? []).map(series => `${series.name}: ${series.values.join(', ')}`),
  ].filter(Boolean).join('\n')).join('\n\n');
}

export function exportResult(surface: AgentSurface): void {
  const name = resultTitle(surface).replace(/[^\p{L}\p{N}._-]+/gu, '-').slice(0, 80) || 'result';
  const blocks = resultBlocks(surface);
  const table = blocks.find(block => block.component === 'Table' || block.component === 'Metrics');
  const csv = Array.isArray(table?.columns) && table.columns.length > 0 && table.columns.every(value => typeof value === 'string') && Array.isArray(table.rows) && table.rows.length > 0 && table.rows.every(row => Array.isArray(row) && row.length === table.columns!.length && row.every(value => typeof value === 'string')) && blocks.length === 1;
  const quote = (value: string) => `"${(/^[=+@\-\t\r]/.test(value) ? "'" + value : value).replaceAll('"', '""')}"`;
  const data = csv ? [table.columns!, ...table.rows!].map(row => row.map(quote).join(',')).join('\r\n') : JSON.stringify(surface, null, 2);
  const url = URL.createObjectURL(new Blob([data], { type: csv ? 'text/csv' : 'application/json' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = `${name}.${csv ? 'csv' : 'json'}`;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
