import type { components } from '../../api/schema';

type Block = components['schemas']['SurfaceComponent'];
type Chart = components['schemas']['SurfaceChart'];

export const stickers = {
  celebrate: { symbol: '🎉', label: 'Celebrate' },
  thanks: { symbol: '🙏', label: 'Thanks' },
  'thumbs-up': { symbol: '👍', label: 'Thumbs up' },
  heart: { symbol: '❤️', label: 'Heart' },
} as const;

export function isChart(chart: Chart | undefined): chart is Chart {
  return !!chart && (chart.kind === 'bar' || chart.kind === 'line') &&
    typeof chart.unit === 'string' && chart.unit.length <= 32 &&
    Array.isArray(chart.labels) && chart.labels.length > 0 && chart.labels.length <= 24 &&
    chart.labels.every((label) => typeof label === 'string' && label.trim().length > 0 && label.length <= 80) &&
    Array.isArray(chart.series) && chart.series.length > 0 && chart.series.length <= 4 &&
    chart.series.every((series) => series && typeof series.name === 'string' && series.name.trim().length > 0 &&
      series.name.length <= 80 && Array.isArray(series.values) && series.values.length === chart.labels.length &&
      series.values.every((value: unknown) => typeof value === 'number' && Number.isFinite(value) && Math.abs(value) <= 1e12));
}

export function isVisual(block: Block): boolean {
  if (block.component === 'Chart') return isChart(block.chart);
  if (block.component === 'Sticker') return !!block.sticker && Object.hasOwn(stickers, block.sticker);
  if (block.component !== 'Image') return false;
  const image = block.image;
  return !!image && typeof image.alt === 'string' && !!image.alt.trim() && image.alt.length <= 240 &&
    (image.pins === undefined || (Array.isArray(image.pins) && image.pins.length <= 8 &&
      image.pins.every((pin) => pin && typeof pin.label === 'string' && !!pin.label.trim() && pin.label.length <= 160 &&
        [pin.x, pin.y].every((value) => typeof value === 'number' && value >= 0 && value <= 1))));
}
