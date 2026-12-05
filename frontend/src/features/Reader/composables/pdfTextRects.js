export function pdfTextRects(spans, textDivs, page) {
  const bounds = page.getBoundingClientRect();
  if (!bounds.width || !bounds.height) return [];
  const range = document.createRange();
  return spans.flatMap(span => {
    const node = textDivs[span.itemIndex]?.firstChild;
    if (node?.nodeType !== Node.TEXT_NODE || span.end > node.length) return [];
    range.setStart(node, span.start);
    range.setEnd(node, span.end);
    return Array.from(range.getClientRects()).filter(rect => rect.width > 0 && rect.height > 0).map(rect => ({
      x: (rect.left - bounds.left) / bounds.width,
      y: (rect.top - bounds.top) / bounds.height,
      width: rect.width / bounds.width,
      height: rect.height / bounds.height,
    }));
  });
}
