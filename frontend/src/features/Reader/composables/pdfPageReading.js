import { buildPageStructure } from './pdfPageStructure.js';
import { boundsOf } from './pdfTextLayout.js';

export const PAGE_READ_LIMIT = 6000;
const parts = ['full', 'left', 'right', 'top', 'bottom'];
const centerX = rect => (rect[0] + rect[2]) / 2;
const centerY = rect => (rect[1] + rect[3]) / 2;

// Coordinates here follow the displayed page, with Y increasing upwards.
// The reader converts them back to PDF coordinates before returning sources.
export function buildPageReading(items, page, documentId, bounds) {
  const structure = buildPageStructure(items, page, documentId, bounds);
  const lines = structure.blocks.flatMap(block => block.lines.map((line, index) => ({
    ...line, region: block.region, offset: index === 0 ? block.offset : 0,
  })));
  const regions = [...new Set(lines.map(line => line.region))].map(region =>
    boundsOf(lines.filter(line => line.region === region).map(line => line.rect)));
  const width = bounds[2] - bounds[0];
  const candidates = regions.flatMap(left => regions.filter(right => right[0] > left[2])
    .map(right => (left[2] + right[0]) / 2));
  let split;
  let score = -Infinity;
  for (const x of candidates) {
    if (Math.abs(x - centerX(bounds)) > width * 0.25) continue;
    const left = lines.filter(line => line.rect[2] <= x);
    const right = lines.filter(line => line.rect[0] >= x);
    if (left.length < 3 || right.length < 3) continue;
    const leftBounds = boundsOf(left.map(line => line.rect));
    const rightBounds = boundsOf(right.map(line => line.rect));
    const overlap = Math.min(leftBounds[3], rightBounds[3]) - Math.max(leftBounds[1], rightBounds[1]);
    if (overlap <= 0 || overlap < Math.min(leftBounds[3] - leftBounds[1], rightBounds[3] - rightBounds[1]) * 0.4) continue;
    const crossing = lines.length - left.length - right.length;
    if (crossing > lines.length * 0.3) continue;
    const candidateScore = Math.min(left.length, right.length) / (1 + Math.abs(x - centerX(bounds)) / width);
    if (candidateScore > score) { score = candidateScore; split = x; }
  }
  return { page, bounds, lines, layout: split === undefined ? 'top-bottom' : 'left-right', split: split ?? centerY(bounds) };
}

export function partBounds(reading, part) {
  if (!parts.includes(part)) throw new Error('读取范围须为 full、left、right、top 或 bottom');
  const [left, bottom, right, top] = reading.bounds;
  const x = reading.layout === 'left-right' ? reading.split : centerX(reading.bounds);
  const y = reading.layout === 'top-bottom' ? reading.split : centerY(reading.bounds);
  return { full: [left, bottom, right, top], left: [left, bottom, x, top], right: [x, bottom, right, top],
    top: [left, y, right, top], bottom: [left, bottom, right, y] }[part];
}

export function selectionPart(reading, rects) {
  const [first, second] = reading.layout === 'left-right' ? ['left', 'right'] : ['bottom', 'top'];
  const low = reading.layout === 'left-right' ? 0 : 1;
  const high = low + 2;
  const sides = new Set();
  for (const rect of rects) {
    if (rect[low] < reading.split) sides.add(first);
    if (rect[high] >= reading.split) sides.add(second);
    // A selected full-width heading needs both sides, even for a short quote.
    if (reading.layout === 'left-right' && reading.lines.some(line => line.rect[0] < reading.split && line.rect[2] > reading.split &&
      rect[0] <= line.rect[2] && rect[2] >= line.rect[0] && rect[1] < line.rect[3] && rect[3] > line.rect[1])) return 'full';
  }
  return sides.size === 1 ? [...sides][0] : 'full';
}

function orderedLines(reading, lines) {
  // Spanning headings separate vertical bands, so a page heading precedes both columns.
  const width = reading.bounds[2] - reading.bounds[0];
  const spanning = lines.filter(line => line.rect[2] - line.rect[0] > width * 0.7).sort((a, b) => b.rect[1] - a.rect[1]);
  const others = lines.filter(line => !spanning.includes(line));
  const ordered = [];
  let top = Infinity;
  for (const separator of [...spanning, null]) {
    const bottom = separator ? centerY(separator.rect) : -Infinity;
    const band = others.filter(line => centerY(line.rect) <= top && centerY(line.rect) > bottom);
    band.sort((a, b) => Number(a.region.slice(1)) - Number(b.region.slice(1)) || b.rect[1] - a.rect[1] || a.offset - b.offset);
    ordered.push(...band);
    if (separator) ordered.push(separator);
    top = bottom;
  }
  return ordered;
}

export function readPagePart(reading, part = 'full', offset = 0, limit = PAGE_READ_LIMIT) {
  const rect = partBounds(reading, part);
  const lines = reading.lines.filter(line => {
    const x = centerX(line.rect), y = centerY(line.rect);
    switch (part) {
      case 'left': return x < rect[2];
      case 'right': return x >= rect[0];
      case 'top': return y >= rect[1];
      case 'bottom': return y < rect[3];
      default: return true;
    }
  });
  let text = '';
  for (const line of orderedLines(reading, lines)) text += (text && !line.offset ? '\n' : '') + line.text;
  const chars = [...text];
  if (!Number.isInteger(offset) || offset < 0 || offset > chars.length) throw new Error('续读位置无效');
  const end = Math.min(chars.length, offset + limit);
  return { page: reading.page, part, layout: reading.layout, offset, rects: [rect],
    text: chars.slice(offset, end).join(''), truncated: end < chars.length,
    nextOffset: end < chars.length ? end : undefined };
}
