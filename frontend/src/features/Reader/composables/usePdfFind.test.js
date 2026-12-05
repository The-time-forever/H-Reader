import assert from 'node:assert/strict';
import test from 'node:test';
import { setImmediate } from 'node:timers/promises';
import { effectScope, ref, shallowRef } from 'vue';
import { usePdfFind } from './usePdfFind.js';

test('PDF find counts repeated terms on a page, navigates across pages and resets on document change', async () => {
  const pages = [
    [{ str: 'Apple and apple.', hasEOL: true }, { str: 'Another apple.' }],
    [{ str: 'Last apple.' }],
  ];
  const pdfDoc = shallowRef({
    numPages: pages.length,
    async getPage(page) {
      return { streamTextContent() {
        const items = pages[page - 1];
        return new ReadableStream({ start(controller) {
          controller.enqueue({ items });
          controller.close();
        } });
      } };
    },
  });
  const currentPage = ref(1);
  const jumps = [];
  const scope = effectScope();
  const find = scope.run(() => usePdfFind({
    pdfDoc, currentPage, pageContainerRefs: {}, textDivsByPage: new Map(),
    GoToPage(page) { currentPage.value = page; jumps.push(page); },
  }));
  try {
    await find.show();
    find.query.value = 'apple';
    await setImmediate();
    assert.deepEqual(find.count.value, { current: 1, total: 4 });
    find.step(false);
    find.step(false);
    assert.deepEqual(find.count.value, { current: 3, total: 4 });
    assert.deepEqual(jumps, []);
    find.step(false);
    assert.deepEqual(find.count.value, { current: 4, total: 4 });
    find.step(true);
    assert.deepEqual(jumps, [2, 1]);

    pdfDoc.value = null;
    await setImmediate();
    assert.equal(find.open.value, false);
    assert.deepEqual(find.count.value, { current: 0, total: 0 });
  } finally {
    scope.stop();
  }
});
