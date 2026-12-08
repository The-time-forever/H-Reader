import test from 'node:test';
import assert from 'node:assert/strict';
import { buildPdfLinkIndex } from './pdfLinkIndex.js';

const text = (str, x, y, width, hasEOL = true) => ({
  str, transform: [1, 0, 0, 1, x, y], width, height: 10, hasEOL,
});

function pdfWithPages(...pages) {
  return {
    numPages: pages.length,
    async getPage(number) {
      return {
        getAnnotations: async () => [],
        getViewport: () => ({
          width: 612, height: 792,
          convertToViewportPoint: (x, y) => [x, 792 - y],
        }),
        streamTextContent: () => new ReadableStream({
          start(controller) {
            controller.enqueue({ items: pages[number - 1] });
            controller.close();
          },
        }),
      };
    },
  };
}

const textColumns = [710, 690, 670, 650].flatMap(y => [
  text('Text on the left side of the page.', 55, y, 226),
  text('Text on the right side of the page.', 320, y, 226),
]);

for (const { spacing, start, width, label } of [
  { spacing: 'near', start: 140, width: 117, label: 261 },
  { spacing: 'far', start: 80, width: 50, label: 166 },
]) {
  test(`links to a left-column equation with a ${spacing} label and one extracted space`, async () => {
    const formula = [
      text('x + y = z', start, 630, width, false),
      text(' ', start + width, 630, 3, false),
      text('(', label, 630, 4, false),
      text('1', label + 4, 630, 5, false),
      text(')', label + 9, 630, 4),
    ];
    const reference = text('Using the result from (1), we estimate position.', 55, 710, 226);
    const { linksByPage, formulaTargets } = await buildPdfLinkIndex(pdfWithPages(
      [...textColumns, ...formula], [reference],
    ));
    const [link] = linksByPage.get(2);
    const span = link.spans[0];
    assert.equal(reference.str.slice(span.start, span.end), '(1)');
    assert.equal(link.target, formulaTargets.get('1'));
    assert.equal(link.target.pageNum, 1);
    assert.equal(link.target.spans.length, 3);
    assert.equal(linksByPage.has(1), false);
  });
}

test('leaves ordinary parentheses and prose with inline math out of the formula index', async () => {
  const { linksByPage, formulaTargets } = await buildPdfLinkIndex(pdfWithPages([
    ...textColumns,
    text('The first numbered choice (2)', 128, 630, 145),
    text('This paragraph uses x = y in case (3)', 108, 610, 165),
    text('(4) A list entry', 55, 590, 90),
    text('See (2), (3), and (4) for examples.', 55, 570, 180),
  ]));
  assert.equal(formulaTargets.size, 0);
  assert.equal(linksByPage.size, 0);
});

test('keeps single-column equation links working', async () => {
  const { linksByPage } = await buildPdfLinkIndex(pdfWithPages([
    text('x = y', 260, 700, 28, false),
    text(' (1)', 400, 700, 18),
    text('See (1) for the result.', 70, 670, 104),
  ]));
  assert.equal(linksByPage.get(1)[0].target.pageNum, 1);
});
