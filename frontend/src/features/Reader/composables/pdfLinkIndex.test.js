import test from 'node:test';
import assert from 'node:assert/strict';
import { buildPdfLinkIndex, parseSelectedFormulaNumber } from './pdfLinkIndex.js';

const text = (str, x, y, width, hasEOL = true) => ({
  str, transform: [1, 0, 0, 1, x, y], width, height: 10, hasEOL,
});

function pdfWithPages(...pages) {
  return {
    numPages: pages.length,
    async getPage(number) {
      const page = pages[number - 1];
      return {
        getAnnotations: async () => page.annotations ?? [],
        getViewport: () => ({
          width: 612, height: 792,
          convertToViewportPoint: (x, y) => [x, 792 - y],
          convertToViewportRectangle: ([x1, y1, x2, y2]) => [x1, 792 - y1, x2, 792 - y2],
        }),
        streamTextContent: () => new ReadableStream({
          start(controller) {
            controller.enqueue({ items: page.items ?? page });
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

const equation = (number, y = 700) => [
  text('x = y', 240, y, 30),
  text(`(${number})`, 500, y, 30),
];

test('matches suffix and appendix numbers across extracted items and keeps the original spans', async () => {
  const reference = [
    text('See Eqs. ', 55, 670, 48, false),
    text('（1', 103, 670, 10, false),
    text('a）', 113, 670, 10, false),
    text(' and (A.1).', 123, 670, 55),
  ];
  const { linksByPage } = await buildPdfLinkIndex(pdfWithPages(
    [...equation('1a'), ...reference],
    [text('References', 55, 740, 75), text('[1] A reference.', 55, 715, 100),
      text('Appendix A. Proof', 55, 680, 100), ...equation('A.1', 650)],
  ));
  const links = linksByPage.get(1);
  assert.deepEqual(links.map(link => [link.number, link.target.pageNum]), [['1a', 1], ['A.1', 2]]);
  assert.deepEqual(links[0].spans.map(span => span.itemIndex), [3, 4]);
  assert.equal(parseSelectedFormulaNumber('（1 a）'), '1a');
  assert.equal(parseSelectedFormulaNumber('(A. 1)'), 'A.1');
  assert.equal(parseSelectedFormulaNumber('Option (1)'), null);
});

test('pairs a number emitted before a nearby function-only formula on the same baseline', async () => {
  const { linksByPage } = await buildPdfLinkIndex(pdfWithPages([
    text('(1)', 408, 700, 18),
    text('f(x)', 382, 700, 23),
    text('Using (1), we get the result.', 55, 650, 160),
  ]));
  assert.equal(linksByPage.get(1)[0].target.spans[0].itemIndex, 0);
});

test('does not pair an isolated label with math across the gutter', async () => {
  const { formulaTargets } = await buildPdfLinkIndex(pdfWithPages([
    ...textColumns,
    text('x = y', 240, 620, 25),
    text('(1)', 525, 620, 18),
  ]));
  assert.equal(formulaTargets.size, 0);
});

test('links same-number parentheses regardless of prose and rejects short prose as a target', async () => {
  const page = [
    ...equation('1'),
    text('Option (1) is selected.', 55, 675, 120),
    text('(1) A list entry', 55, 650, 90),
    text('If x = y, see (2)', 370, 625, 140),
    text('The total achievable rate (1) is limited.', 55, 600, 180),
    text('The unrelated numbers (2) and (9) stay plain.', 55, 575, 210),
  ];
  const { linksByPage, formulaTargets } = await buildPdfLinkIndex(pdfWithPages(page));
  assert.deepEqual([...formulaTargets.keys()], ['1']);
  assert.deepEqual(linksByPage.get(1).map(link => link.spans[0].itemIndex), [2, 3, 5]);
});

test('uses explicit appendix scope and skips ambiguous targets within the same scope', async () => {
  const { linksByPage } = await buildPdfLinkIndex(pdfWithPages(
    [...equation('1'), ...equation('1', 680), text('See Eq. (1).', 55, 640, 78)],
    [text('Appendix A', 55, 740, 70), ...equation('1'), text('Using (1), we get the result.', 55, 650, 160)],
  ));
  assert.equal(linksByPage.has(1), false);
  assert.equal(linksByPage.get(2)[0].target.pageNum, 2);
});

test('native formula destinations disambiguate duplicates and reject ordinary parentheses at the landing position', async () => {
  const { linksByPage } = await buildPdfLinkIndex(pdfWithPages(
    [...equation('1'), ...equation('1', 670), text('Option (1) is selected.', 200, 580, 170)],
    {
      items: [
        text('Eq. (1)', 55, 700, 35),
        text('Eq. (1)', 55, 660, 35),
      ],
      annotations: [
        { subtype: 'Link', dest: [0, { name: 'XYZ' }, null, 670], rect: [55, 697, 90, 709] },
        { subtype: 'Link', dest: [0, { name: 'XYZ' }, null, 580], rect: [55, 657, 90, 669] },
      ],
    },
  ));
  assert.equal(linksByPage.get(2).length, 1);
  assert.equal(linksByPage.get(2)[0].target.y, 792 - 670);
});

test('a native link to a plain parenthetical label cannot create a formula target', async () => {
  const { linksByPage } = await buildPdfLinkIndex(pdfWithPages(
    [text('Option (1) is selected.', 200, 700, 170)],
    {
      items: [text('See (1)', 55, 700, 40)],
      annotations: [
        { subtype: 'Link', dest: [0, { name: 'XYZ' }, null, 700], rect: [55, 697, 95, 709] },
      ],
    },
  ));
  assert.equal(linksByPage.size, 0);
});

test('pairs a fraction with a detached punctuation and number, then links both prose references', async () => {
  const { linksByPage, formulaTargets } = await buildPdfLinkIndex(pdfWithPages([
    ...textColumns,
    text('var(TOA) ≥ ', 375, 620, 44, false),
    text('1', 450, 626, 5),
    text('8π² B Ts F', 422, 613, 39),
    text('c SNR', 460, 613, 23),
    text(', ', 484, 620, 8, false),
    text('(', 536, 620, 4, false),
    text('5', 540, 620, 5, false),
    text(')', 545, 620, 4),
    text('CRB in (5) can be achieved. Thus (5)', 320, 579, 225),
    text('provides intuition about the signal.', 320, 567, 195),
  ]));
  const target = formulaTargets.get('5');
  assert.equal(target.spans.length, 3);
  assert.equal(target.spans[0].itemIndex, 13);
  assert.equal(linksByPage.get(1).length, 2);
  assert.ok(linksByPage.get(1).every(link => link.target === target && link.spans[0].itemIndex === 16));
});

test('finds equation labels attached to math tails split off by scripts', async () => {
  const { formulaTargets, linksByPage } = await buildPdfLinkIndex(pdfWithPages([
    ...textColumns,
    text('n = arg min', 116, 630, 53),
    text('‖v − p‖²', 171, 628, 45),
    text('2 , (12)', 212, 627, 69),
    text('n = ', 125, 610, 22),
    text('√', 150, 609, 9),
    text('e jangle(v1), (14)', 170, 609, 111),
    text('Since x = y, the following holds', 55, 590, 150),
    text('in this case, (16)', 210, 590, 71),
    text('Based on (14) and (12), see (16).', 55, 570, 170),
  ]));
  assert.deepEqual([...formulaTargets.keys()], ['12', '14']);
  assert.deepEqual(linksByPage.get(1).map(link => [link.number, link.target.spans[0].itemIndex]),
    [['14', 13], ['12', 10]]);
});

test('excludes stacked parenthesized superscripts from formula targets and references', async () => {
  const { formulaTargets, linksByPage } = await buildPdfLinkIndex(pdfWithPages(
    [...equation('1'), text('See (1).', 55, 665, 45)],
    [
      text('Δ + x', 400, 700, 55, false),
      { ...text('(1)', 455, 704, 12), height: 7 },
      { ...text('ECA', 455, 696, 15), height: 7 },
      text('See (1).', 55, 665, 45),
    ],
  ));
  assert.equal(formulaTargets.get('1').pageNum, 1);
  assert.deepEqual(linksByPage.get(2).map(link => link.spans[0].itemIndex), [3]);
  assert.equal(linksByPage.get(2)[0].target.pageNum, 1);
});
