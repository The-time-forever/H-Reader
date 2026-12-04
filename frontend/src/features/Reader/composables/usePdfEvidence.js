import { ref, watch, getCurrentScope, onScopeDispose } from 'vue';
import { buildPageReading, readPagePart, selectionPart, partBounds, PAGE_READ_LIMIT } from './pdfPageReading.js';
import { buildTextLayout, contextFromBlocks, findBlocks, searchBlocks } from './pdfTextLayout.js';
import { buildPageStructure, structureSlice, selectBlocks, blocksAtSelection, searchStructure } from './pdfPageStructure.js';

const normalRect = ([x1, y1, x2, y2]) => [
  Math.min(x1, x2), Math.min(y1, y2), Math.max(x1, x2), Math.max(y1, y2),
];

function intersects(a, b) {
  return a[0] <= b[2] && a[2] >= b[0] && a[1] <= b[3] && a[3] >= b[1];
}

function enclose(rects) {
  return rects.reduce(([x1, y1, x2, y2], rect) => [
    Math.min(x1, rect[0]), Math.min(y1, rect[1]), Math.max(x2, rect[2]), Math.max(y2, rect[3]),
  ]);
}

export function usePdfEvidence({ pdfDoc, bookPath, pageCanvasRefs, GoToPage, getReadingPosition, restoreReadingPosition }) {
  const highlight = ref(null);
  const origin = ref(null);
  let pendingJump;
  let highlightTimer;
  if (getCurrentScope()) onScopeDispose(resetSourceNavigation);
  const textCache = new Map();
  const layoutCache = new Map();
  const structureCache = new Map();
  const readingCache = new Map();
  const documentId = () => pdfDoc.value?.fingerprints?.[0];
  watch(pdfDoc, () => {
    textCache.clear();
    layoutCache.clear();
    structureCache.clear();
    readingCache.clear();
    resetSourceNavigation();
  }, { flush: 'sync' });

  watch(bookPath, resetSourceNavigation, { flush: 'sync' });

  function clearSourceHighlight() {
    clearTimeout(highlightTimer);
    pendingJump = undefined;
    highlight.value = null;
  }

  function resetSourceNavigation() {
    clearSourceHighlight();
    origin.value = null;
  }

  function returnFromSource() {
    const position = origin.value;
    resetSourceNavigation();
    if (position) restoreReadingPosition(position);
  }

  function activeDocument(documentIdExpected, expectedPath) {
    if (!pdfDoc.value || documentId() !== documentIdExpected || bookPath.value !== expectedPath) {
      throw new Error('PDF 已切换或尚未载入');
    }
    return pdfDoc.value;
  }

  function captureLocation(quote, point) {
    const doc = pdfDoc.value;
    const selection = window.getSelection();
    if (!doc || (!point && !selection?.rangeCount)) return Promise.resolve(null);

    const selectionRects = point
      ? [new DOMRect(point.x, point.y, 0, 0)]
      : [...selection.getRangeAt(0).getClientRects()].filter(rect => rect.width && rect.height);
    const pending = Object.entries(pageCanvasRefs).flatMap(([number, canvas]) => {
      const bounds = canvas.getBoundingClientRect();
      if (!bounds.width || !bounds.height) return [];
      const local = selectionRects.map(rect => [
        Math.max(0, rect.left - bounds.left),
        Math.max(0, rect.top - bounds.top),
        Math.min(bounds.width, rect.right - bounds.left),
        Math.min(bounds.height, rect.bottom - bounds.top),
      ]).filter(([x1, y1, x2, y2]) => point ? x2 >= x1 && y2 >= y1 : x2 > x1 && y2 > y1);
      if (!local.length) return [];
      const page = Number(number);
      return [doc.getPage(page).then(proxy => {
        const viewport = proxy.getViewport({ scale: 1 });
        const convert = (x, y) => viewport.convertToPdfPoint(
          x * viewport.width / bounds.width, y * viewport.height / bounds.height,
        );
        const rects = local.slice(0, 64).map(([x1, y1, x2, y2]) => (
          normalRect([...convert(x1, y1), ...convert(x2, y2)])
        ));
        return { page, rects };
      })];
    });
    return Promise.all(pending).then(regions => (
      regions.length && doc === pdfDoc.value
        ? { documentId: doc.fingerprints[0], regions: regions.slice(0, 8), quote: quote.slice(0, 2000) }
        : null
    ));
  }

  function pageText(doc, page) {
    if (pdfDoc.value !== doc) throw new Error('PDF 已切换');
    if (!textCache.has(page)) {
      if (textCache.size >= 64) textCache.delete(textCache.keys().next().value);
      const pending = doc.getPage(page).then(async proxy => {
        // The macOS WebView supports stream readers even where async stream iteration is unavailable.
        const reader = proxy.streamTextContent().getReader();
        const items = [];
        try {
          while (true) {
            const { done, value } = await reader.read();
            if (done) break;
            items.push(...value.items);
          }
        } finally {
          reader.releaseLock();
        }
        return items.filter(item => item.str && item.transform).map(item => {
          const [a, b, c, d, x, y] = item.transform;
          const scale = Math.hypot(a, b) || 1;
          const along = [a / scale * item.width, b / scale * item.width];
          const corners = [[x, y], [x + along[0], y + along[1]],
            [x + c, y + d], [x + along[0] + c, y + along[1] + d]];
          return {
            text: item.str + (item.hasEOL ? '\n' : ' '),
            rect: enclose(corners.map(([px, py]) => [px, py, px, py])),
            rotated: Math.abs(b) > Math.abs(a) * 0.1,
          };
        });
      });
      textCache.set(page, pending);
      pending.catch(() => {
        if (textCache.get(page) === pending) textCache.delete(page);
      });
    }
    return textCache.get(page);
  }

  async function pageLayout(doc, page) {
    if (!layoutCache.has(page)) {
      if (layoutCache.size >= 64) layoutCache.delete(layoutCache.keys().next().value);
      const pending = pageText(doc, page).then(items => buildTextLayout(items, page));
      layoutCache.set(page, pending);
      pending.catch(() => {
        if (layoutCache.get(page) === pending) layoutCache.delete(page);
      });
    }
    return layoutCache.get(page);
  }

  async function pageStructure(doc, page) {
    if (!Number.isInteger(page) || page < 1 || page > doc.numPages) throw new Error('页码超出范围');
    if (!structureCache.has(page)) {
      if (structureCache.size >= 64) structureCache.delete(structureCache.keys().next().value);
      const pending = Promise.all([pageText(doc, page), doc.getPage(page)]).then(([items, proxy]) =>
        buildPageStructure(items, page, doc.fingerprints[0], proxy.view));
      structureCache.set(page, pending);
      pending.catch(() => {
        if (structureCache.get(page) === pending) structureCache.delete(page);
      });
    }
    return structureCache.get(page);
  }

  async function pageReading(doc, page) {
    if (!Number.isInteger(page) || page < 1 || page > doc.numPages) throw new Error('页码超出范围');
    if (!readingCache.has(page)) {
      if (readingCache.size >= 64) readingCache.delete(readingCache.keys().next().value);
      const pending = Promise.all([pageText(doc, page), doc.getPage(page)]).then(([items, proxy]) => {
        const viewport = proxy.getViewport({ scale: 1 });
        const height = viewport.height;
        const toDisplay = rect => {
          const [x1, y1, x2, y2] = viewport.convertToViewportRectangle(rect);
          return normalRect([x1, height - y1, x2, height - y2]);
        };
        const toPDF = rect => normalRect([
          ...viewport.convertToPdfPoint(rect[0], height - rect[1]),
          ...viewport.convertToPdfPoint(rect[2], height - rect[3]),
        ]);
        const reading = buildPageReading(items.map(item => ({ ...item, rect: toDisplay(item.rect) })),
          page, doc.fingerprints[0], [0, 0, viewport.width, height]);
        return { reading, toDisplay, toPDF };
      });
      readingCache.set(page, pending);
      pending.catch(() => { if (readingCache.get(page) === pending) readingCache.delete(page); });
    }
    return readingCache.get(page);
  }

  async function initialPageEvidence(anchor, path) {
    const doc = activeDocument(anchor.documentId, path);
    const pages = [...new Set(anchor.regions.map(region => region.page))].slice(0, 8);
    const sources = [];
    for (const page of pages) {
      const { reading, toDisplay, toPDF } = await pageReading(doc, page);
      const rects = anchor.regions.filter(region => region.page === page).flatMap(region => region.rects.map(toDisplay));
      const part = selectionPart(reading, rects);
      const source = readPagePart(reading, part, 0, Math.floor(PAGE_READ_LIMIT / pages.length));
      sources.push({ ...source, rects: source.rects.map(toPDF) });
    }
    activeDocument(anchor.documentId, path);
    return { sources };
  }

  async function initialStructureEvidence(anchor, path) {
    const doc = activeDocument(anchor.documentId, path);
    const sources = [];
    const structures = [];
    for (const page of [...new Set(anchor.regions.map(region => region.page))].slice(0, 8)) {
      const structure = await pageStructure(doc, page);
      const selected = anchor.regions.filter(region => region.page === page)
        .flatMap(region => blocksAtSelection(structure, region));
      const ids = [...new Set(selected.map(block => block.blockId))];
      if (ids.length) sources.push(...selectBlocks(structure, ids));
      const start = Math.max(0, structure.blocks.findIndex(block => ids.includes(block.blockId)) - 3);
      structures.push(structureSlice(structure, start, 8));
    }
    activeDocument(anchor.documentId, path);
    return { sources, structures };
  }

  async function readContext(doc, regions, before, after, ensureActive) {
    const firstPage = Math.min(...regions.map(region => region.page));
    const lastPage = Math.max(...regions.map(region => region.page));
    // Three neighboring pages on each side cover the maximum requested expansion.
    const start = Math.max(1, firstPage - Math.max(1, before));
    const end = Math.min(doc.numPages, lastPage + Math.max(1, after));
    const blocks = [];
    for (let page = start; page <= end; page++) {
      ensureActive();
      blocks.push(...await pageLayout(doc, page));
    }
    ensureActive();
    // Match each page separately so a whitespace anchor cannot select another page.
    const indices = regions.flatMap(region => {
      const pageBlocks = blocks.filter(block => block.page === region.page);
      return findBlocks(pageBlocks, region).map(index => blocks.indexOf(pageBlocks[index]));
    });
    const sources = contextFromBlocks(blocks, indices, before, after);
    if (!sources.length) {
      return [{ ...regions[0], text: '', uncertain: true, notice: '此位置没有可提取的文字。' }];
    }
    if (start > 1 || end < doc.numPages) {
      sources[0].notice = '仅检查了锚点及请求扩展范围内的相邻页；范围外的页面尚未检查。';
    }
    return sources;
  }

  async function inlineAnchor(anchor, path) {
    const id = documentId();
    const doc = activeDocument(id, path);
    const page = await doc.getPage(anchor.pageNum);
    activeDocument(id, path);
    const viewport = page.getViewport({ scale: 1 });
    const [x, y] = viewport.convertToPdfPoint(anchor.x * viewport.width, anchor.y * viewport.height);
    return { documentId: id, regions: [{ page: anchor.pageNum, rects: [[x, y, x, y]] }] };
  }

  async function initialEvidence(anchor, path, contextReading = false) {
    if (!anchor) return [];
    const doc = activeDocument(anchor.documentId, path);
    if (contextReading) {
      return readContext(doc, anchor.regions.slice(0, 8), 1, 1,
        () => activeDocument(anchor.documentId, path));
    }
    return Promise.all(anchor.regions.slice(0, 4).map(async region => {
      const bounds = enclose(region.rects);
      const [x1, y1, x2, y2] = bounds;
      const items = await pageText(doc, region.page);
      const text = items.filter(item => intersects(item.rect, [x1 - 32, y1 - 26, x2 + 32, y2 + 26]))
        .map(item => item.text).join('').trim();
      return { ...region, text: text.slice(0, 900) || anchor.quote };
    }));
  }

  async function executeTool(request, path, signal) {
    const doc = activeDocument(request.documentId, path);
    const args = request.args;
    const validPage = page => Number.isInteger(page) && page >= 1 && page <= doc.numPages;
    const ensureActive = () => {
      signal?.throwIfAborted();
      activeDocument(request.documentId, path);
    };
    ensureActive();

    switch (request.name) {
      case 'search_pdf': {
        const word = typeof args.query === 'string' && args.query.trim().toLowerCase();
        if (!word || word.length > 200) throw new Error('请输入要查找的词或短语');
        const sources = [];
        if (request.contextReading) {
          for (let page = 1; page <= doc.numPages && sources.length < 6; page++) {
            ensureActive();
            const structure = await pageStructure(doc, page);
            const { reading, toDisplay } = await pageReading(doc, page);
            sources.push(...searchStructure(structure, word, 6 - sources.length).map(match => ({
              page, rects: match.rects, text: match.text, sourceType: 'search',
              part: selectionPart(reading, match.rects.map(toDisplay)), layout: reading.layout,
            })));
          }
          ensureActive();
          return { sources };
        }
        for (let page = 1; page <= doc.numPages && sources.length < 6; page++) {
          ensureActive();
          const items = await pageText(doc, page);
          const text = items.map(item => item.text).join('');
          const index = text.toLowerCase().indexOf(word);
          if (index < 0) continue;
          let offset = 0;
          const rects = items.filter(item => {
            const start = offset;
            offset += item.text.length;
            return start < index + word.length && offset > index;
          }).map(item => item.rect);
          sources.push({ page, rects, text: text.slice(Math.max(0, index - 100), index + word.length + 160) });
        }
        ensureActive();
        return { sources };
      }
      case 'read_pdf_page': {
        const { reading, toPDF } = await pageReading(doc, args.page);
        const source = readPagePart(reading, args.part ?? 'full', args.offset ?? 0);
        ensureActive();
        return { sources: [{ ...source, rects: source.rects.map(toPDF) }] };
      }
      case 'get_pdf_structure': {
        const structure = await pageStructure(doc, args.page);
        ensureActive();
        return { sources: [], structures: [structureSlice(structure, args.cursor ?? 0)] };
      }
      case 'read_pdf_blocks': {
        const structure = await pageStructure(doc, args.page);
        const sources = selectBlocks(structure, args.blockIds, args.before ?? 0, args.after ?? 0);
        ensureActive();
        return { sources };
      }
      case 'read_pdf_context': {
        const { location, before = 1, after = 1 } = args;
        if (!location || !validPage(location.page) || !location.rects?.length ||
            location.rects.some(rect => !Array.isArray(rect) || rect.length !== 4 || !rect.every(Number.isFinite))) {
          throw new Error('阅读位置无效，请重新选择或搜索');
        }
        if (![before, after].every(value => Number.isInteger(value) && value >= 0 && value <= 3)) {
          throw new Error('前后各可读取零到三段');
        }
        return { sources: await readContext(doc, [location], before, after, ensureActive) };
      }
      case 'read_pdf_pages': {
        const { start, end } = args;
        if (!validPage(start) || !validPage(end) || end < start || end - start > 2) {
          throw new Error('请输入有效页码，每次最多读取三页');
        }
        const sources = [];
        for (let page = start; page <= end; page++) {
          ensureActive();
          const items = await pageText(doc, page);
          const text = items.map(item => item.text).join('');
          sources.push({ page, text: text.length > 1600 ? text.slice(0, 1600) + ' [truncated]' : text });
        }
        return { sources };
      }
      case 'read_pdf_region':
      case 'render_pdf_region': {
        if (!validPage(args.page)) throw new Error('页码超出范围');
        const proxy = await doc.getPage(args.page);
        const [left, bottom, right, top] = proxy.view;
        let readingInfo;
        if (request.name === 'render_pdf_region' && request.contextReading) readingInfo = await pageReading(doc, args.page);
        const input = readingInfo
          ? readingInfo.toPDF(partBounds(readingInfo.reading, args.part ?? 'full'))
          : args.rect ?? (request.name === 'render_pdf_region' ? proxy.view : null);
        if (!Array.isArray(input) || input.length !== 4 || !input.every(Number.isFinite)) {
          throw new Error('请输入有效的 PDF 区域');
        }
        const [x1, y1, x2, y2] = normalRect(input);
        const rect = [Math.max(x1, left), Math.max(y1, bottom), Math.min(x2, right), Math.min(y2, top)];
        if (rect[2] <= rect[0] || rect[3] <= rect[1]) throw new Error('区域超出页面范围');
        ensureActive();
        if (request.name === 'read_pdf_region') {
          const items = await pageText(doc, args.page);
          const text = items.filter(item => intersects(item.rect, rect)).map(item => item.text).join('');
          return { sources: [{ page: args.page, rects: [rect], text }] };
        }
        const natural = proxy.getViewport({ scale: 1 });
        const area = normalRect(natural.convertToViewportRectangle(rect));
        const scale = Math.min(3, 1100 / Math.max(area[2] - area[0], area[3] - area[1]));
        const viewport = proxy.getViewport({ scale });
        const canvas = document.createElement('canvas');
        canvas.width = Math.ceil((area[2] - area[0]) * scale);
        canvas.height = Math.ceil((area[3] - area[1]) * scale);
        const task = proxy.render({
          canvasContext: canvas.getContext('2d'), viewport,
          // Tool rendering must also finish while the desktop window is inactive.
          ...(request.contextReading ? { intent: 'print' } : {}),
          transform: [1, 0, 0, 1, -area[0] * scale, -area[1] * scale],
        });
        const cancel = () => task.cancel();
        signal?.addEventListener('abort', cancel, { once: true });
        try {
          await task.promise;
          ensureActive();
          return {
            sources: [{ page: args.page, rects: [rect], ...(readingInfo ? { part: args.part ?? 'full', layout: readingInfo.reading.layout } : {}) }],
            image: canvas.toDataURL('image/jpeg', 0.82),
          };
        } finally {
          signal?.removeEventListener('abort', cancel);
        }
      }
      default: throw new Error('未知的 PDF 工具');
    }
  }

  async function showSource(source) {
    const doc = pdfDoc.value;
    if (!doc || source.documentId !== documentId() || source.page < 1 || source.page > doc.numPages) return;
    const position = getReadingPosition();
    if (!position) return;
    clearSourceHighlight();
    const jump = Symbol();
    pendingJump = jump;
    let rects = [];
    if (source.rects?.length) {
      const proxy = await doc.getPage(source.page);
      if (pendingJump !== jump) return;
      const viewport = proxy.getViewport({ scale: 1 });
      rects = source.rects.map((rect, index) => {
        const [x1, y1, x2, y2] = normalRect(viewport.convertToViewportRectangle(rect));
        return { key: `pdf-source-${index}`, x: x1 / viewport.width, y: y1 / viewport.height,
          width: Math.max(0.004, (x2 - x1) / viewport.width),
          height: Math.max(0.004, (y2 - y1) / viewport.height) };
      });
    }
    origin.value ??= position;
    GoToPage(source.page, rects[0]?.y ?? 0);
    highlight.value = rects.length ? { page: source.page, rects } : null;
    highlightTimer = setTimeout(clearSourceHighlight, 1000);
  }

  return {
    documentId, captureLocation, initialEvidence, initialPageEvidence, initialStructureEvidence, executeTool, showSource, inlineAnchor,
    highlight, origin, clearSourceHighlight, returnFromSource,
  };
}
