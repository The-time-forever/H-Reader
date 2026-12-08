import { ref } from 'vue';
import { parseSelectedFormulaNumber } from './pdfLinkIndex.js';

function firstSelectedTextRect(range, textLayers) {
  const fragment = range.cloneRange();
  for (const layer of textLayers) {
    const walker = document.createTreeWalker(layer, NodeFilter.SHOW_TEXT);
    while (walker.nextNode()) {
      const node = walker.currentNode;
      if (!range.intersectsNode(node)) continue;

      const start = node === range.startContainer ? range.startOffset : 0;
      const end = node === range.endContainer ? range.endOffset : node.length;
      const firstCharacter = node.data.slice(start, end).search(/\S/);
      if (firstCharacter < 0) continue;

      fragment.setStart(node, start + firstCharacter);
      fragment.setEnd(node, end);
      const rect = Array.from(fragment.getClientRects()).find(rect => rect.width > 0 && rect.height > 0);
      if (rect) return rect;
    }
  }
  return null;
}

/**
 * useFormulaNavigation - 公式导航 Composable
 * 
 * 功能：
 * - PDF 加载后读取 PDF.js 文本流
 * - 使用 PDF 链接索引提供的公式目标
 * - 监听用户文本选择，检测是否选中了公式编号
 * - 显示悬浮窗，支持跳转到公式位置和返回原位置
 * 
 * @param {Object} options
 * @param {Ref} options.readerContainer - 阅读器容器 ref
 * @param {Object} options.pageContainerRefs - 页面容器引用
 */
export function useFormulaNavigation({
  readerContainer,
  pageContainerRefs,
  textDivsByPage,
}) {
  let linksByPage = new Map();
  const jumpTarget = ref(null);
  let targetTimer;
  // 当前选中的公式信息
  const selectedFormula = ref(null);
  const selectedText = ref('');
  const selectionPoint = ref(null);
  const selectionTopLeft = ref(null);
  const selectedIsFormulaNumber = ref(false);
  const selectionActionPending = ref(false);
  const selectionInputActive = ref(false);
  // 悬浮窗显示状态
  const showFormulaPopup = ref(false);
  // 悬浮窗位置（视口坐标）
  const popupPosition = ref({ x: 0, y: 0 });
  // 跳转前的滚动位置
  const previousScrollPosition = ref(null);
  // 是否已跳转到公式位置（用于显示"返回"按钮）
  const hasJumped = ref(false);

  // 内部状态
  let selectionEvents;

  function setFormulaLinks(links) {
    linksByPage = links;
  }

  function formulaAtSelection(range, number, textLayers) {
    for (const layer of textLayers) {
      const pageNum = Number(layer.closest('.pdf-page-container')?.dataset.pageNum);
      const textDivs = textDivsByPage.get(pageNum);
      for (const link of linksByPage.get(pageNum) ?? []) {
        if (link.target.kind !== 'formula' || link.number !== number) continue;
        const overlaps = link.spans.some(span => {
          const node = textDivs?.[span.itemIndex]?.firstChild;
          if (node?.nodeType !== Node.TEXT_NODE || !range.intersectsNode(node) || span.end > node.length) return false;
          const fragment = document.createRange();
          fragment.setStart(node, span.start);
          fragment.setEnd(node, span.end);
          return range.compareBoundaryPoints(Range.END_TO_START, fragment) < 0 &&
            range.compareBoundaryPoints(Range.START_TO_END, fragment) > 0;
        });
        if (overlaps) return link.target;
      }
    }
    return null;
  }

  /**
   * 设置文本选择监听（在 PDF 加载完成后调用）
   */
  function setupSelectionListener() {
    cleanupSelectionListener();
    selectionEvents = new AbortController();
    const options = { signal: selectionEvents.signal };
    let pointerDown = false;
    let pointerEnd = null;

    function updateSelection() {
      if (hasJumped.value || pointerDown || selectionActionPending.value || selectionInputActive.value) return;

      const selection = window.getSelection();
      const text = selection?.toString().trim();
      if (!text || selection.isCollapsed || !selection.rangeCount) {
        showFormulaPopup.value = false;
        return;
      }

      const range = selection.getRangeAt(0);
      const reader = readerContainer.value;
      // WebKit can anchor a whole text item at its enclosing page element.
      const textLayers = reader?.contains(range.commonAncestorContainer)
        ? Array.from(reader.querySelectorAll('.textLayer')).filter(layer => range.intersectsNode(layer))
        : [];
      if (!textLayers.length) {
        showFormulaPopup.value = false;
        return;
      }

      const formulaNumber = parseSelectedFormulaNumber(text);
      const formula = formulaNumber ? formulaAtSelection(range, formulaNumber, textLayers) : null;
      const rect = range.getBoundingClientRect();
      const firstTextRect = firstSelectedTextRect(range, textLayers);
      selectionTopLeft.value = firstTextRect ? { x: firstTextRect.left, y: firstTextRect.top } : null;
      const focusRange = range.cloneRange();
      focusRange.collapse(selection.focusNode === range.startContainer && selection.focusOffset === range.startOffset);
      const focusRect = focusRange.getBoundingClientRect();
      selectionPoint.value = pointerEnd ?? {
        x: focusRect.height ? focusRect.left : rect.right,
        y: focusRect.height ? focusRect.top + focusRect.height / 2 : rect.bottom,
      };
      const y = selectionPoint.value.y;
      popupPosition.value = {
        x: selectionPoint.value.x,
        top: focusRect.height ? Math.min(focusRect.top, y) : y,
        bottom: focusRect.height ? Math.max(focusRect.bottom, y) : y,
      };
      selectedText.value = text;
      selectedIsFormulaNumber.value = Boolean(formula);
      selectedFormula.value = formula;
      showFormulaPopup.value = true;
    }

    document.addEventListener('pointerdown', (event) => {
      if (event.target.closest('.selection-action-menu') || selectionActionPending.value) return;
      pointerDown = true;
      pointerEnd = null;
      if (!hasJumped.value) showFormulaPopup.value = false;
    }, options);
    document.addEventListener('pointerup', (event) => {
      pointerDown = false;
      if (event.button === 0 && readerContainer.value?.contains(event.target)) {
        pointerEnd = { x: event.clientX, y: event.clientY };
        updateSelection();
      }
    }, options);
    document.addEventListener('pointercancel', () => { pointerDown = false; }, options);
    document.addEventListener('selectionchange', updateSelection, options);
    document.addEventListener('keydown', (event) => {
      if (event.shiftKey && event.key.startsWith('Arrow')) pointerEnd = null;
      if (event.key === 'Escape' && !hasJumped.value && !selectionActionPending.value && !selectionInputActive.value) {
        showFormulaPopup.value = false;
      }
    }, options);
  }

  function cleanupSelectionListener() {
    selectionEvents?.abort();
  }

  function clearJumpTarget() {
    clearTimeout(targetTimer);
    jumpTarget.value = null;
  }

  function jumpToTarget(target) {
    const reader = readerContainer.value;
    const page = target && pageContainerRefs[target.pageNum];
    if (!reader || !page) return;

    if (!hasJumped.value) {
      previousScrollPosition.value = { scrollTop: reader.scrollTop, scrollLeft: reader.scrollLeft };
    }
    hasJumped.value = true;
    showFormulaPopup.value = false;
    window.getSelection()?.removeAllRanges();
    const bounds = page.getBoundingClientRect();
    reader.scrollTo({
      top: reader.scrollTop + bounds.top - reader.getBoundingClientRect().top
        + bounds.height * target.yRatio - reader.clientHeight / 3,
      behavior: 'instant',
    });
    clearJumpTarget();
    jumpTarget.value = target;
    targetTimer = setTimeout(clearJumpTarget, 12000);
  }

  function jumpToFormula() {
    jumpToTarget(selectedFormula.value);
  }

  /**
   * 返回跳转前的位置
   */
  function returnToPreviousPosition() {
    if (!previousScrollPosition.value || !readerContainer.value) return;

    readerContainer.value.scrollTo({
      top: previousScrollPosition.value.scrollTop,
      left: previousScrollPosition.value.scrollLeft,
      behavior: 'instant',
    });

    clearJumpTarget();
    hasJumped.value = false;
    previousScrollPosition.value = null;
    showFormulaPopup.value = false; // 返回后关闭悬浮窗
  }

  function dismissSelectionMenu() {
    showFormulaPopup.value = false;
    clearJumpTarget();
    hasJumped.value = false;
    previousScrollPosition.value = null;
  }

  /**
   * 清理所有资源
   */
  function cleanup() {
    cleanupSelectionListener();
    linksByPage = new Map();
    selectedFormula.value = null;
    selectedText.value = '';
    showFormulaPopup.value = false;
    clearJumpTarget();
    hasJumped.value = false;
    previousScrollPosition.value = null;
  }

  return {
    selectedFormula,
    selectedText,
    selectionPoint,
    selectionTopLeft,
    selectedIsFormulaNumber,
    selectionActionPending,
    selectionInputActive,
    showFormulaPopup,
    popupPosition,
    hasJumped,
    setFormulaLinks,
    jumpToTarget,
    jumpTarget,
    setupSelectionListener,
    jumpToFormula,
    returnToPreviousPosition,
    dismissSelectionMenu,
    cleanup,
  };
}
