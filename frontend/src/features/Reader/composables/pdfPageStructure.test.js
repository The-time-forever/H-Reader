import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { shallowRef, ref } from 'vue';
import { buildPageStructure, searchStructure } from './pdfPageStructure.js';
import { usePdfEvidence } from './usePdfEvidence.js';
import { buildPageReading, readPagePart, selectionPart } from './pdfPageReading.js';

const line = (text, x, y, width = 200, height = 12) => ({ text, rect: [x, y, x + width, y + height] });
const build = (items, id = 'document') => buildPageStructure(items, 1, id, [0, 0, 612, 792]);
const fixtures = JSON.parse(readFileSync(new URL('./fixtures/pageStructureGeometry.json', import.meta.url)));

for (const fixture of fixtures) {
  test(`real geometry keeps selected column separate: ${fixture.name}`, () => {
    // Coordinates come from real papers. Every text item has been replaced
    // with a synthetic label, so the fixture contains no article passages.
    const structure = buildPageStructure(fixture.items, fixture.page, 'fixture', fixture.bounds);
    const target = fixture.items.find(item => item.text.startsWith(`column${fixture.expectedColumn}_`) &&
      item.rect[0] <= fixture.target[2] && item.rect[2] >= fixture.target[0] &&
      item.rect[1] <= fixture.target[3] && item.rect[3] >= fixture.target[1]);
    assert.ok(target);
    const result = searchStructure(structure, target.text);
    assert.ok(result.length);
    const columns = [...result.map(block => block.text).join(' ').matchAll(/column(\d+)_/gu)].map(match => Number(match[1]));
    assert.ok(columns.length);
    assert.ok(columns.every(column => column === fixture.expectedColumn), JSON.stringify(result));
  });
}

test('four columns and full-width heading retain separate regions and original line breaks', () => {
  const items = [line('Full-width heading', 20, 750, 570)];
  for (let col = 0; col < 4; col++) {
    for (let row = 0; row < 8; row++) items.push(line(`Column ${col} line ${row}`, 20 + col * 145, 700 - row * 18, 125));
  }
  const structure = build(items);
  for (let col = 0; col < 4; col++) {
    const result = searchStructure(structure, `Column ${col} line 2`);
    assert.ok(result.length);
    assert.ok(result.every(block => !block.text.match(new RegExp(`Column [^${col}]`))));
    assert.ok(structure.blocks.some(block => block.text.includes(`Column ${col}`) && block.text.includes('\n')));
  }
});

function readerFor(items, viewportOverride, navigation = {}) {
  const draws = [];
  const proxy = {
    view: [0, 0, 612, 792],
    streamTextContent() {
      let done = false;
      return { getReader: () => ({ async read() {
        if (done) return { done: true };
        done = true;
        return { done: false, value: { items: items.map(item => ({
          str: item.text, transform: [12, 0, 0, 12, item.rect[0], item.rect[1]], width: item.rect[2] - item.rect[0], hasEOL: true,
        })) } };
      }, releaseLock() {} }) };
    },
    getViewport({ scale }) {
      return viewportOverride || { width: 612 * scale, height: 792 * scale, convertToPdfPoint: (x, y) => [x / scale, 792 - y / scale], convertToViewportRectangle: ([x1, y1, x2, y2]) => [x1 * scale, (792 - y1) * scale, x2 * scale, (792 - y2) * scale] };
    },
    render(args) { draws.push(args); return { promise: Promise.resolve(), cancel() {} }; },
  };
  const pdfDoc = shallowRef({ fingerprints: ['document'], numPages: 1, async getPage() { return proxy; } });
  const reader = usePdfEvidence({ pdfDoc, bookPath: ref('/test.pdf'), pageCanvasRefs: {}, ...navigation });
  const run = (name, args, signal, contextReading = true) => reader.executeTool({ name, args, contextReading, documentId: 'document' }, '/test.pdf', signal);
  return { reader, run, pdfDoc, draws };
}

test('search and page reading reject cancelled, invalid and switched requests', async () => {
  const { run, pdfDoc } = readerFor([line('Selected target', 50, 650)]);
  const search = await run('search_pdf', { query: 'target' });
  assert.equal(search.sources[0].part, 'top');
  assert.equal(search.sources[0].sourceType, 'search');
  for (const name of ['get_pdf_structure', 'read_pdf_blocks', 'read_pdf_context']) {
    await assert.rejects(run(name, { page: 1 }), /未知/);
  }
  await assert.rejects(run('read_pdf_page', { page: 2 }), /页码/);
  await assert.rejects(run('search_pdf', { query: '' }), /查找/);
  await assert.rejects(run('read_pdf_page', { page: 1 }, AbortSignal.abort()), /abort/i);
  pdfDoc.value = null;
  await assert.rejects(run('search_pdf', { query: 'target' }), /切换/);
});

test('blank page reading returns an empty source with its page range', async () => {
  const { reader, run } = readerFor([]);
  const result = await run('read_pdf_page', { page: 1 });
  assert.equal(result.sources[0].text, '');
  assert.equal(result.sources[0].part, 'full');
  assert.equal(result.sources[0].page, 1);
  const initial = await reader.initialPageEvidence({ documentId: 'document',
    regions: [{ page: 1, rects: [[40, 700, 100, 712]] }] }, '/test.pdf');
  assert.equal(initial.sources[0].text, '');
});

test('inline page, region and search tools still read the document', async () => {
  const { run } = readerFor([line('Inline target', 50, 650)]);
  const pages = await run('read_pdf_pages', { start: 1, end: 1 }, undefined, false);
  assert.match(pages.sources[0].text, /Inline target/);
  const region = await run('read_pdf_region', { page: 1, rect: [40, 640, 280, 680] }, undefined, false);
  assert.match(region.sources[0].text, /Inline target/);
  const search = await run('search_pdf', { query: 'target' }, undefined, false);
  assert.match(search.sources[0].text, /Inline target/);
});

test('whole page and half screenshots render the requested range', async () => {
  const { run, draws } = readerFor([line('Target', 50, 650)]);
  const labels = [];
  const previous = globalThis.document;
  globalThis.document = { createElement() {
    const context = { strokeRect() {}, fillRect() {}, measureText() { return { width: 15 }; }, fillText(text) { labels.push(text); } };
    return { getContext() { return context; }, toDataURL() { return 'data:image/jpeg;base64,test'; } };
  } };
  try {
    const whole = await run('render_pdf_region', { page: 1 });
    const crop = await run('render_pdf_region', { page: 1, part: 'top' });
    assert.ok(whole.image && crop.image);
    assert.equal(crop.sources[0].part, 'top');
    assert.equal(crop.structures, undefined);
    assert.deepEqual(labels, []);
    assert.equal(draws.length, 2);
    assert.equal(draws[0].intent, 'print');
    assert.notDeepEqual(whole.sources[0].rects, crop.sources[0].rects);
    await assert.rejects(run('render_pdf_region', { page: 1, part: 'invalid' }), /读取范围/);
  } finally { globalThis.document = previous; }
});

test('superscripts stay with their text line and search crosses fragment boundaries', () => {
 const structure = build([line('x', 50, 700, 8), line('2', 59, 704, 4, 6), line(' plus y', 65, 700, 40)]);
 assert.equal(structure.blocks.length, 1);
 assert.equal(structure.blocks[0].text, 'x 2 plus y');
 const long = build([line('a'.repeat(595)+'hello world'+'b'.repeat(50),50,700)]);
 assert.equal(searchStructure(long,'hello world').length, 2);
});

test('page reading detects columns and selects left/right without mixing text', () => {
  const items = [];
  for (let row = 0; row < 9; row++) {
    items.push(line(`LEFT ${row}`, 30, 720 - row * 22, 240));
    items.push(line(`RIGHT ${row}`, 330, 720 - row * 22, 240));
  }
  const reading = buildPageReading(items, 1, 'test', [0, 0, 612, 792]);
  assert.equal(reading.layout, 'left-right');
  assert.equal(selectionPart(reading, [[50, 710, 200, 735]]), 'left');
  assert.equal(selectionPart(reading, [[350, 710, 450, 735]]), 'right');
  assert.equal(selectionPart(reading, [[200, 710, 400, 735]]), 'full');
  assert.doesNotMatch(readPagePart(reading, 'left').text, /RIGHT/);
  assert.doesNotMatch(readPagePart(reading, 'right').text, /LEFT/);
  assert.equal(readPagePart(reading).text.match(/LEFT|RIGHT/g).length, 18);
});

test('single column uses top/bottom and the midpoint retains whole lines exactly once', () => {
  const reading = buildPageReading([line('TOP', 40, 700), line('MID', 40, 392), line('BOTTOM', 40, 100)], 1, 'test', [0, 0, 612, 792]);
  assert.equal(reading.layout, 'top-bottom');
  assert.equal(selectionPart(reading, [[40, 700, 100, 712]]), 'top');
  assert.equal(selectionPart(reading, [[40, 100, 100, 112]]), 'bottom');
  assert.equal(selectionPart(reading, [[40, 390, 100, 402]]), 'full');
  assert.equal(readPagePart(reading, 'top').text, 'TOP\nMID');
  assert.equal(readPagePart(reading, 'bottom').text, 'BOTTOM');
});

test('four-column bilingual geometry keeps the two displayed halves separate', () => {
  const fixture = fixtures.find(fixture => fixture.name.includes('Bilingual'));
  const reading = buildPageReading(fixture.items, fixture.page, 'test', fixture.bounds);
  assert.equal(reading.layout, 'left-right');
  const left = readPagePart(reading, 'left', 0, 100000).text;
  const right = readPagePart(reading, 'right', 0, 100000).text;
  const leftColumns = new Set([...left.matchAll(/column(\d+)_/g)].map(match => match[1]));
  const rightColumns = new Set([...right.matchAll(/column(\d+)_/g)].map(match => match[1]));
  assert.ok(leftColumns.size && rightColumns.size);
  assert.ok([...leftColumns].every(column => !rightColumns.has(column)));
});

test('page title precedes columns and selecting a spanning title reads the whole page', () => {
  const items = [line('TITLE', 20, 750, 570)];
  for (let row = 0; row < 8; row++) {
    items.push(line(`LEFT ${row}`, 30, 700 - row * 22, 240));
    items.push(line(`RIGHT ${row}`, 330, 700 - row * 22, 240));
  }
  const reading = buildPageReading(items, 1, 'test', [0, 0, 612, 792]);
  assert.ok(readPagePart(reading).text.startsWith('TITLE\nLEFT'));
  assert.equal(selectionPart(reading, [[30, 750, 80, 760]]), 'full');
});

test('dense page continuation returns every Unicode character without block metadata', () => {
  const original = '测😀试'.repeat(4200);
  const reading = buildPageReading([line(original, 40, 700)], 1, 'test', [0, 0, 612, 792]);
  const first = readPagePart(reading);
  assert.equal([...first.text].length, 6000);
  assert.equal(first.nextOffset, 6000);
  let recovered = first.text;
  let next = first;
  while (next.nextOffset !== undefined) {
    next = readPagePart(reading, 'full', next.nextOffset);
    recovered += next.text;
  }
  assert.equal(recovered, original);
  assert.equal(next.truncated, false);
  assert.equal(first.blockId, undefined);
  assert.throws(() => readPagePart(reading, 'full', -1), /续读/);
});

test('normal page tool and automatic selection use the same part and preserve PDF coordinates', async () => {
  const items = [];
  for (let row = 0; row < 8; row++) {
    items.push(line(`LEFT ${row}`, 30, 700 - row * 22, 240));
    items.push(line(`RIGHT ${row}`, 330, 700 - row * 22, 240));
  }
  const { reader, run } = readerFor(items);
  const initial = await reader.initialPageEvidence({ documentId: 'document', regions: [{ page: 1, rects: [[40, 700, 150, 712]] }] }, '/test.pdf');
  assert.equal(initial.sources[0].part, 'left');
  assert.equal(initial.structures, undefined);
  const result = await run('read_pdf_page', { page: 1, part: 'left' });
  assert.deepEqual(result.sources[0], initial.sources[0]);
  assert.equal(result.sources[0].rects[0][0], 0);
  const search = await run('search_pdf', { query: 'RIGHT 3' });
  assert.equal(search.sources[0].part, 'right');
  assert.equal(search.sources[0].blockId, undefined);
  await assert.rejects(run('read_pdf_page', { page: 2 }), /页码/);
  await assert.rejects(run('read_pdf_page', { page: 1, part: 'invalid' }), /读取范围/);
});

test('rotated PDF selection uses displayed top/bottom and maps source back to PDF space', async () => {
  const viewport = { width: 792, height: 612,
    convertToViewportRectangle: ([x1, y1, x2, y2]) => [y1, x1, y2, x2],
    convertToPdfPoint: (x, y) => [y, x],
  };
  const { reader } = readerFor([line('ROTATED TOP', 40, 200, 100)], viewport);
  const initial = await reader.initialPageEvidence({ documentId: 'document', regions: [{ page: 1, rects: [[40, 200, 100, 212]] }] }, '/test.pdf');
  assert.equal(initial.sources[0].part, 'top');
  assert.deepEqual(initial.sources[0].rects[0], [0, 0, 306, 792]);
});

test('source highlight expires after one second while return position survives', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let returned;
  const position = { page: 7, offset: 0.4 };
  const { reader, pdfDoc } = readerFor([line('Target', 50, 650)], undefined, {
    GoToPage() {}, getReadingPosition: () => position, restoreReadingPosition: value => { returned = value; },
  });
  const source = { documentId: 'document', page: 1, rects: [[50, 650, 250, 662]] };
  await reader.showSource(source);
  assert.ok(reader.highlight.value);
  t.mock.timers.tick(500);
  await reader.showSource(source);
  t.mock.timers.tick(999);
  assert.ok(reader.highlight.value);
  t.mock.timers.tick(1);
  assert.equal(reader.highlight.value, null);
  assert.deepEqual(reader.origin.value, position);
  reader.returnFromSource();
  assert.deepEqual(returned, position);
  assert.equal(reader.origin.value, null);
  await reader.showSource(source);
  pdfDoc.value = null;
  assert.equal(reader.highlight.value, null);
  assert.equal(reader.origin.value, null);
  t.mock.timers.tick(1000);
});
