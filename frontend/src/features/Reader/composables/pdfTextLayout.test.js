import test from 'node:test';
import assert from 'node:assert/strict';
import { ref } from 'vue';
import { buildTextLayout, contextFromBlocks, findBlocks, searchBlocks } from './pdfTextLayout.js';
import { usePdfEvidence } from './usePdfEvidence.js';

const line = (text, x, y, width = 210) => ({ text, rect: [x, y, x + width, y + 12] });
const region = block => ({ page: block.page, rects: block.rects, offset: block.offset });

test('two columns are read downwards and a heading stays above both', () => {
  const blocks = buildTextLayout([
    line('Heading', 50, 760, 510),
    line('Left first', 50, 700), line('Right first', 330, 700),
    line('Left second', 50, 660), line('Right second', 330, 660),
    line('Left third', 50, 620), line('Right third', 330, 620),
  ], 1);
  assert.deepEqual(blocks.map(block => block.text), [
    'Heading', 'Left first', 'Left second', 'Left third', 'Right first', 'Right second', 'Right third',
  ]);
  const selected = findBlocks(blocks, { rects: [[60, 664, 100, 668]] });
  const sources = contextFromBlocks(blocks, selected);
  assert.deepEqual(sources.map(source => source.text), ['Left first', 'Left second', 'Left third']);
});

test('search returns separate matches on the same page and merges repetitions in a paragraph', () => {
  const blocks = buildTextLayout([
    line('Target occurs, and target repeats.', 50, 700),
    line('This is the same paragraph.', 50, 684),
    line('Another TARGET match.', 50, 630),
  ], 1);
  assert.equal(blocks.length, 2);
  assert.equal(searchBlocks(blocks, 'target').length, 2);
  assert.equal(searchBlocks(blocks, 'same   paragraph').length, 1);
});

test('long text is bounded and can be resumed without losing a fragment', () => {
  const text = '文'.repeat(7200);
  const blocks = buildTextLayout([line(text, 50, 700)], 1);
  let current = blocks[0];
  let recovered = '';
  while (current) {
    const sources = contextFromBlocks(blocks, findBlocks(blocks, region(current)), 0, 3);
    assert.ok(sources.reduce((n, source) => n + [...source.text].length, 0) <= 3000);
    recovered += sources.map(source => source.text).join('');
    const after = sources.at(-1).after;
    current = after ? blocks[findBlocks(blocks, after)[0]] : undefined;
  }
  assert.equal(recovered, text);
});

test('search can match a phrase crossing a long paragraph fragment boundary', () => {
  const blocks = buildTextLayout([line('a'.repeat(895) + 'hello world' + 'b'.repeat(50), 50, 700)], 1);
  const matches = searchBlocks(blocks, 'hello world');
  assert.equal(matches.length, 1);
  assert.match(matches[0].text, /hello world/);
  assert.equal(findBlocks(blocks, matches[0]).length, 2);
});

function readerFor(pages) {
  const pdfDoc = ref({
    fingerprints: ['test-document'], numPages: pages.length,
    async getPage(page) {
      return { streamTextContent() {
        let done = false;
        return { getReader: () => ({
          async read() {
            if (done) return { done: true };
            done = true;
            return { done: false, value: { items: pages[page - 1].map(item => ({
              str: item.text, transform: [12, 0, 0, 12, item.rect[0], item.rect[1]],
              width: item.rect[2] - item.rect[0], hasEOL: true,
            })) } };
          }, releaseLock() {},
        }) };
      } };
    },
  });
  const reader = usePdfEvidence({ pdfDoc, bookPath: ref('/test.pdf'), pageCanvasRefs: {} });
  const run = (name, args, signal) => reader.executeTool({
    name, args, contextReading: false, documentId: 'test-document',
  }, '/test.pdf', signal);
  return { reader, run, pdfDoc };
}

test('normal tool entry points search, expand across pages, and keep continuation positions', async () => {
  const { run } = readerFor([
    [line('Previous paragraph', 50, 100)],
    [line('Target paragraph', 50, 700), line('Next paragraph', 50, 640)],
  ]);
  const search = await run('search_pdf', { query: 'Target' });
  const result = await run('read_pdf_context', { location: region(search.sources[0]) });
  assert.deepEqual(result.sources.map(source => source.text), ['Previous paragraph', 'Target paragraph', 'Next paragraph']);
  assert.deepEqual(result.sources.map(source => source.page), [1, 2, 2]);
  assert.ok(result.sources[0].after);
});

test('initial selection expands all selected paragraphs with a bounded result', async () => {
  const { reader } = readerFor([[
    line('Before', 50, 700), line('Selected A', 50, 650),
    line('Selected B', 50, 600), line('After', 50, 550),
  ]]);
  const sources = await reader.initialEvidence({ documentId: 'test-document', regions: [
    { page: 1, rects: [[60, 650, 100, 658], [60, 600, 100, 608]] },
  ] }, '/test.pdf', true);
  assert.deepEqual(sources.map(source => source.text), ['Before', 'Selected A', 'Selected B', 'After']);
});

test('blank pages, invalid arguments, cancellation and switched documents are explicit', async () => {
  const { run, pdfDoc } = readerFor([[]]);
  const blank = await run('read_pdf_context', { location: { page: 1, rects: [[0, 0, 10, 10]] } });
  assert.equal(blank.sources[0].uncertain, true);
  assert.match(blank.sources[0].notice, /没有可提取/);
  await assert.rejects(run('read_pdf_context', { location: { page: 2, rects: [[0, 0, 10, 10]] } }), /位置无效/);
  await assert.rejects(run('read_pdf_context', { location: { page: 1, rects: [[0, 0, 10, 10]] }, before: 4 }), /零到三/);
  const controller = new AbortController();
  controller.abort();
  await assert.rejects(run('search_pdf', { query: 'word' }, controller.signal));
  pdfDoc.value = null;
  await assert.rejects(run('search_pdf', { query: 'word' }), /PDF 已切换/);
});

test('rotation and excessive selection report uncertainty or truncation', () => {
  const blocks = buildTextLayout(Array.from({ length: 12 }, (_, i) => ({
    ...line('Text '.repeat(150), 50, 740 - i * 30), rotated: true,
  })), 1);
  const sources = contextFromBlocks(blocks, blocks.map((_, i) => i));
  assert.ok(sources.every(source => source.uncertain));
  assert.ok(sources.every(source => source.truncated));
  assert.ok(sources.at(-1).after);
});
