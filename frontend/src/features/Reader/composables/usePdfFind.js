import { computed, nextTick, ref, shallowRef, watch } from 'vue';
import { readPdfTextItems } from './readPdfTextItems.js';
import { pdfTextRects } from './pdfTextRects.js';

function pdfFindPattern(query) {
  const escaped = query.trim().replace(/[.*+?^${}()|[\]\\]/gu, '\\$&');
  return new RegExp(escaped.replace(/\s+/gu, '\\s+'), 'giu');
}

function indexPdfFindPage(items) {
  let text = '';
  const offsets = [];
  for (const item of items) {
    if (typeof item.str !== 'string') continue;
    const start = text.length;
    text += item.str;
    offsets.push({ start, end: text.length });
    if (item.hasEOL) text += '\n';
  }
  return { text, offsets };
}

function matchSpans(offsets, start, end) {
  let low = 0;
  let high = offsets.length;
  while (low < high) {
    const mid = Math.floor((low + high) / 2);
    if (offsets[mid].end <= start) low = mid + 1;
    else high = mid;
  }

  const spans = [];
  for (let itemIndex = low; itemIndex < offsets.length && offsets[itemIndex].start < end; itemIndex++) {
    const item = offsets[itemIndex];
    const from = Math.max(item.start, start);
    const to = Math.min(item.end, end);
    if (from < to) spans.push({ itemIndex, start: from - item.start, end: to - item.start });
  }
  return spans;
}

export function usePdfFind({ pdfDoc, currentPage, pageContainerRefs, textDivsByPage, GoToPage }) {
  const open = ref(false);
  const input = ref(null);
  const query = ref('');
  const searching = ref(false);
  const failed = ref(false);
  const results = shallowRef([]);
  const index = ref(-1);
  const match = computed(() => results.value[index.value]);
  const count = computed(() => ({ current: index.value + 1, total: results.value.length }));
  const textIndex = new Map();
  let pendingScroll;

  const highlight = computed(() => {
    if (!match.value) return null;
    const { page, spans } = match.value;
    const divs = textDivsByPage.get(page);
    const pageContainer = pageContainerRefs[page];
    if (!divs || !pageContainer) return null;
    return { page, rects: pdfTextRects(spans, divs, pageContainer) };
  });

  watch(highlight, (result) => {
    if (pendingScroll !== match.value || !result?.rects.length) return;
    pendingScroll = null;
    const first = result.rects[0];
    GoToPage(result.page, first.y, first.x + first.width / 2);
  }, { flush: 'post' });

  function select(next) {
    index.value = next;
    pendingScroll = match.value;
    if (match.value.page !== currentPage.value) GoToPage(match.value.page, 0);
  }

  watch(pdfDoc, () => {
    textIndex.clear();
    open.value = false;
    query.value = '';
  }, { flush: 'sync' });

  watch([query, open, pdfDoc], async ([value, visible, doc], _, onCleanup) => {
    results.value = [];
    index.value = -1;
    pendingScroll = null;
    failed.value = false;
    searching.value = Boolean(value.trim() && visible && doc);
    if (!searching.value) return;

    let cancelled = false;
    onCleanup(() => { cancelled = true; });
    const pattern = pdfFindPattern(value);
    const found = [];
    try {
      for (let page = 1; page <= doc.numPages; page++) {
        let pending = textIndex.get(page);
        if (!pending) {
          pending = doc.getPage(page)
            .then(proxy => readPdfTextItems(proxy, { disableNormalization: true }))
            .then(indexPdfFindPage);
          textIndex.set(page, pending);
        }
        const { text, offsets } = await pending;
        if (cancelled) return;
        for (const hit of text.matchAll(pattern)) {
          found.push({ page, spans: matchSpans(offsets, hit.index, hit.index + hit[0].length) });
        }
      }
      results.value = found;
      if (found.length) {
        const firstNearby = found.findIndex(result => result.page >= currentPage.value);
        select(Math.max(0, firstNearby));
      }
    } catch (error) {
      if (cancelled) return;
      textIndex.clear();
      failed.value = true;
      console.warn('PDF 全文搜索失败', error);
    } finally {
      if (!cancelled) searching.value = false;
    }
  });

  async function show() {
    if (!pdfDoc.value) return;
    open.value = true;
    await nextTick();
    input.value?.focus();
    input.value?.select();
  }

  function close() {
    open.value = false;
    query.value = '';
  }

  function step(previous) {
    const total = results.value.length;
    if (total > 1) select((index.value + (previous ? -1 : 1) + total) % total);
  }

  return { open, input, query, searching, failed, count, highlight, show, close, step };
}
