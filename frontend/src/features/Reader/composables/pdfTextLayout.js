// PDF coordinates grow upwards. Reading order runs down each column, then right.
export const CONTEXT_CHAR_LIMIT = 3000;
const BLOCK_CHAR_LIMIT = 900;

export function boundsOf(rects) {
  return rects.reduce((a, b) => [Math.min(a[0], b[0]), Math.min(a[1], b[1]),
    Math.max(a[2], b[2]), Math.max(a[3], b[3])]);
}

function overlaps(a, b) {
  return a[0] <= b[2] && a[2] >= b[0] && a[1] <= b[3] && a[3] >= b[1];
}

const clean = text => text.replace(/\s+/gu, ' ').trim();
const length = text => [...text].length;

function makeLines(items) {
  const rows = [];
  for (const item of [...items].sort((a, b) => b.rect[3] - a.rect[3] || a.rect[0] - b.rect[0])) {
    const height = item.rect[3] - item.rect[1];
    let row = rows.find(candidate => Math.abs(candidate.top - item.rect[3]) <= Math.max(2, height * 0.3));
    if (!row) {
      row = { top: item.rect[3], items: [] };
      rows.push(row);
    }
    row.items.push(item);
  }
  return rows.flatMap(row => {
    const segments = [];
    for (const item of row.items.sort((a, b) => a.rect[0] - b.rect[0])) {
      let segment = segments.at(-1);
      if (!segment || item.rect[0] - segment.rect[2] > Math.max(18, (item.rect[3] - item.rect[1]) * 2)) {
        segment = { text: '', rect: item.rect, uncertain: false };
        segments.push(segment);
      }
      segment.text += item.text;
      segment.rect = boundsOf([segment.rect, item.rect]);
      segment.uncertain ||= Boolean(item.rotated);
    }
    return segments.map(line => ({ ...line, text: clean(line.text),
      uncertain: line.uncertain || segments.length > 2 })).filter(line => line.text);
  });
}

function columnGroups(lines) {
  if (lines.length < 4) return [lines];
  // A gutter must separate several lines on both sides. Full-width headings
  // split the page into vertical bands so they don't join the columns.
  const edges = [...new Set(lines.flatMap(line => [line.rect[0], line.rect[2]]))].sort((a, b) => a - b);
  let best;
  for (let i = 1; i < edges.length; i++) {
    if (edges[i] - edges[i - 1] < 18) continue;
    const x = (edges[i] + edges[i - 1]) / 2;
    const left = lines.filter(line => line.rect[2] < x);
    const right = lines.filter(line => line.rect[0] > x);
    const spanning = lines.filter(line => line.rect[0] <= x && line.rect[2] >= x);
    if (left.length < 2 || right.length < 2 || spanning.length > Math.max(2, lines.length * 0.15)) continue;
    const score = Math.min(left.length, right.length) - spanning.length;
    if (!best || score > best.score) best = { x, spanning, score };
  }
  if (!best) return [lines];
  const groups = [];
  let remaining = lines.filter(line => !best.spanning.includes(line));
  const appendColumns = band => {
    for (const side of [band.filter(line => line.rect[2] < best.x), band.filter(line => line.rect[0] > best.x)]) {
      if (side.length) groups.push(side);
    }
  };
  for (const heading of best.spanning.sort((a, b) => b.rect[3] - a.rect[3])) {
    appendColumns(remaining.filter(line => line.rect[3] > heading.rect[3]));
    remaining = remaining.filter(line => line.rect[3] <= heading.rect[3]);
    groups.push([heading]);
  }
  appendColumns(remaining);
  return groups;
}

export function buildTextLayout(items, page) {
  const blocks = [];
  let paragraph = -1;
  for (const group of columnGroups(makeLines(items))) {
    let block;
    let previous;
    for (const line of group.sort((a, b) => b.rect[3] - a.rect[3])) {
      const height = line.rect[3] - line.rect[1];
      const previousHeight = previous && previous.rect[3] - previous.rect[1];
      const gap = previous ? previous.rect[1] - line.rect[3] : 0;
      const newParagraph = !previous || gap > Math.max(height * 0.7, 5) ||
        Math.abs(height - previousHeight) > height * 0.25 ||
        Math.abs(line.rect[0] - previous.rect[0]) > height * 1.2;
      if (newParagraph) paragraph++;
      if (newParagraph || length(block.text) + length(line.text) + 1 > BLOCK_CHAR_LIMIT) {
        block = { page, rects: [], text: '', uncertain: false, offset: 0, paragraph };
        blocks.push(block);
      }
      // Unusually long individual lines need their own resumable fragments.
      const characters = [...line.text];
      for (let start = 0; start < characters.length; start += BLOCK_CHAR_LIMIT) {
        if (start) {
          block = { page, rects: [], text: '', uncertain: true, offset: start, paragraph,
            joinBefore: /\s/u.test(characters[start - 1] + characters[start]) };
          blocks.push(block);
        }
        block.text = clean(`${block.text} ${characters.slice(start, start + BLOCK_CHAR_LIMIT).join('')}`);
        block.rects.push(line.rect);
        block.uncertain ||= line.uncertain;
      }
      previous = line;
    }
  }
  return blocks;
}

function location(block) {
  return { page: block.page, rects: block.rects, offset: block.offset || 0 };
}

export function findBlocks(blocks, region) {
  if (!region.rects?.length) return [];
  let indices = blocks.flatMap((block, index) => block.rects.some(rect => region.rects.some(target => overlaps(rect, target))) ? [index] : []);
  if (region.offset !== undefined && indices.length) {
    const exact = indices.filter(index => (blocks[index].offset || 0) === region.offset);
    if (exact.length) indices = exact;
  }
  if (indices.length) return indices;
  // Pointer anchors can fall in whitespace immediately beside the text.
  const target = boundsOf(region.rects);
  let distance = Infinity;
  let nearest = -1;
  blocks.forEach((block, index) => {
    const rect = boundsOf(block.rects);
    const dx = Math.max(rect[0] - target[2], target[0] - rect[2], 0);
    const dy = Math.max(rect[1] - target[3], target[1] - rect[3], 0);
    const value = Math.hypot(dx, dy);
    if (value < distance) { distance = value; nearest = index; }
  });
  return distance <= 36 ? [nearest] : [];
}

export function contextFromBlocks(blocks, selected, before = 1, after = 1) {
  if (!selected.length) return [];
  const first = Math.min(...selected);
  const last = Math.max(...selected);
  let start = Math.max(0, first - before);
  let end = Math.min(blocks.length - 1, last + after);
  const size = () => blocks.slice(start, end + 1).reduce((sum, block) => sum + length(block.text), 0);
  const requestedStart = start;
  const requestedEnd = end;
  while ((size() > CONTEXT_CHAR_LIMIT || end - start >= 8) && end > start) {
    if (start < first) start++;
    else end--;
  }
  return blocks.slice(start, end + 1).map((block, i) => ({
    ...block,
    before: start + i > 0 ? location(blocks[start + i - 1]) : undefined,
    after: start + i + 1 < blocks.length ? location(blocks[start + i + 1]) : undefined,
    truncated: start !== requestedStart || end !== requestedEnd,
  }));
}

export function searchBlocks(blocks, query, limit = 6) {
  const needle = clean(query).toLowerCase();
  const paragraphs = new Map();
  for (const block of blocks) {
    if (!paragraphs.has(block.paragraph)) paragraphs.set(block.paragraph, []);
    paragraphs.get(block.paragraph).push(block);
  }
  const matches = [];
  for (const fragments of paragraphs.values()) {
    let text = '';
    const spans = fragments.map(block => {
      if (text && (!block.offset || block.joinBefore)) text += ' ';
      const start = text.length;
      text += block.text;
      return { block, start, end: text.length };
    });
    const index = text.toLowerCase().indexOf(needle);
    if (index < 0) continue;
    const matched = spans.filter(span => span.start < index + needle.length && span.end > index);
    matches.push({ ...matched[0].block,
      rects: matched.flatMap(span => span.block.rects),
      offset: matched.length === 1 ? matched[0].block.offset : undefined,
      text: text.slice(Math.max(0, index - 100), index + needle.length + 160),
    });
    if (matches.length >= limit) break;
  }
  return matches;
}
