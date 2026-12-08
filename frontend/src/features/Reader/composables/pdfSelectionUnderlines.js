function isTextRect(rect) {
  return Array.isArray(rect) && rect.length === 4 &&
    rect.every(value => Number.isFinite(value) && value >= 0 && value <= 100) &&
    rect[2] > rect[0] && rect[3] > rect[1];
}

function textRectsInRegion(rawRects = []) {
  const rects = rawRects.filter(isTextRect);
  // A DOM range can report both a selected span and its enclosing text bounds.
  const tolerance = 0.001;
  return rects.filter(([left, top, right, bottom], index) => !rects.some(
    ([outerLeft, outerTop, outerRight, outerBottom], otherIndex) => {
      const area = (right - left) * (bottom - top);
      const outerArea = (outerRight - outerLeft) * (outerBottom - outerTop);
      return outerLeft <= left + tolerance && outerRight >= right - tolerance &&
        outerTop <= top + tolerance && outerBottom >= bottom - tolerance &&
        (outerArea > area || (outerArea === area && otherIndex < index));
    },
  ));
}

export function inlineSelectionRegions(selection) {
  return (selection?.regions ?? []).flatMap(region => {
    if (region.coordinateSpace !== 'percent') return [];
    const rects = textRectsInRegion(region.rects ?? []);
    return rects.length ? [{ page: region.page, rects }] : [];
  });
}

export function readSelectionRegions(selection, canvases) {
  if (!selection?.rangeCount || selection.isCollapsed) return [];
  const rects = Array.from(selection.getRangeAt(0).getClientRects());
  return Object.entries(canvases).flatMap(([page, canvas]) => {
    const bounds = canvas.getBoundingClientRect();
    if (!bounds.width || !bounds.height) return [];
    const local = rects.map(rect => [
      Math.max(0, (rect.left - bounds.left) / bounds.width * 100),
      Math.max(0, (rect.top - bounds.top) / bounds.height * 100),
      Math.min(100, (rect.right - bounds.left) / bounds.width * 100),
      Math.min(100, (rect.bottom - bounds.top) / bounds.height * 100),
    ].map(value => Math.round(value * 10000) / 10000));
    const textRects = textRectsInRegion(local);
    return textRects.length ? [{ page: Number(page), rects: textRects }] : [];
  });
}

export function groupSelectionUnderlines(sources) {
  const pages = new Map();
  for (const [kind, marks] of Object.entries(sources)) {
    for (const mark of marks) {
      if (mark.underlineHidden) continue;
      const regions = kind === 'inline' ? inlineSelectionRegions(mark.selection) : mark.selectionRegions;
      for (const [regionIndex, { page, rects }] of (regions ?? []).entries()) {
        for (const [index, rect] of (rects ?? []).entries()) {
          if (!isTextRect(rect)) continue;
          if (!pages.has(page)) pages.set(page, []);
          pages.get(page).push({ kind, rect, key: `${kind}:${mark.id}:${regionIndex}:${index}` });
        }
      }
    }
  }
  return pages;
}
