import { computed, ref, shallowRef, watch } from 'vue';
import { buildPdfLinkIndex } from './pdfLinkIndex';

import { pdfTextRects } from './pdfTextRects.js';

export function usePdfLinks({ pdfDoc, textDivsByPage, pageContainerRefs, jumpTarget, jumpToTarget, setFormulaTargets }) {
  const links = shallowRef(new Map());
  const preview = ref(null);
  let pointerStart;

  watch(pdfDoc, async (pdf, _, onCleanup) => {
    let current = true;
    onCleanup(() => { current = false; });
    links.value = new Map();
    setFormulaTargets(new Map());
    hideLinkPreview();
    if (!pdf) return;
    try {
      const index = await buildPdfLinkIndex(pdf, () => current);
      if (current) {
        links.value = index.linksByPage;
        setFormulaTargets(index.formulaTargets);
      }
    } catch (error) {
      if (current) console.warn('建立 PDF 链接索引失败', error);
    }
  });

  const linkRectsByPage = computed(() => {
    const pages = new Map();
    for (const [pageNum, textDivs] of textDivsByPage) {
      const page = pageContainerRefs[pageNum];
      if (!page) continue;
      const regions = (links.value.get(pageNum) ?? []).flatMap(link => {
        const rects = pdfTextRects(link.spans, textDivs, page).map((rect, index) => ({
          ...rect, key: `${link.id}:${index}`, kind: link.target.kind, link,
          focusable: !link.hitRect && index === 0, visualOnly: Boolean(link.hitRect),
        }));
        if (link.hitRect) rects.push({
          ...link.hitRect, key: `${link.id}:native`, kind: link.target.kind, link,
          focusable: true, hitOnly: rects.length > 0,
        });
        return rects;
      });
      const target = jumpTarget.value;
      if (target) {
        const spans = target.spans.filter(span => span.pageNum === pageNum);
        regions.push(...pdfTextRects(spans, textDivs, page).map((rect, index) => ({
          ...rect, key: `target:${index}`, kind: target.kind, selected: true,
        })));
      }
      pages.set(pageNum, regions);
    }
    return pages;
  });

  function linkAt(event) {
    const page = event.target.closest?.('.pdf-page-container');
    if (!page || event.target.closest('.pdf-page-marker, .pdf-note-editor')) return;
    const regions = linkRectsByPage.value.get(Number(page.dataset.pageNum));
    if (!regions?.length) return;
    const bounds = page.getBoundingClientRect();
    const x = (event.clientX - bounds.left) / bounds.width;
    const y = (event.clientY - bounds.top) / bounds.height;
    return regions.find(rect => rect.link && !rect.visualOnly && x >= rect.x && x <= rect.x + rect.width &&
      y >= rect.y && y <= rect.y + rect.height)?.link;
  }

  function hideLinkPreview() {
    preview.value = null;
  }

  function showLinkPreview(link, x, y) {
    if (preview.value?.id === link.id) return;
    preview.value = {
      id: link.id, text: link.target.preview,
      x: Math.max(8, Math.min(x, window.innerWidth - Math.min(360, window.innerWidth - 16) - 8)),
      y,
      above: y > window.innerHeight / 2,
    };
  }

  function onLinkFocus(event, link) {
    const rect = event.currentTarget.getBoundingClientRect();
    showLinkPreview(link, rect.left, rect.bottom);
  }

  function onLinkPointerMove(event) {
    const link = event.buttons === 0 ? linkAt(event) : null;
    event.currentTarget.classList.toggle('pdf-link-hover', Boolean(link));
    if (link) showLinkPreview(link, event.clientX, event.clientY);
    else hideLinkPreview();
  }

  function onLinkPointerDown(event) {
    pointerStart = event.button === 0 ? { x: event.clientX, y: event.clientY } : null;
    hideLinkPreview();
  }

  function followPdfLink(event) {
    const start = pointerStart;
    pointerStart = null;
    if (!start || Math.hypot(event.clientX - start.x, event.clientY - start.y) > 4 ||
      window.getSelection()?.isCollapsed === false) return false;
    const link = linkAt(event);
    if (!link) return false;
    jumpToTarget(link.target);
    return true;
  }

  function activateLink(link) {
    hideLinkPreview();
    jumpToTarget(link.target);
  }

  return { linkRectsByPage, preview, hideLinkPreview, onLinkPointerMove, onLinkPointerDown,
    followPdfLink, onLinkFocus, activateLink };

}
