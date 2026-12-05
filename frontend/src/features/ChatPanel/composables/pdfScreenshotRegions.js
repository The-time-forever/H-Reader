// Indices refer to the full image list, including images without PDF coordinates.
export function pdfScreenshotRegions(attachments, documentId) {
  return attachments.flatMap(({ screenshotRegion }, index) => {
    if (!screenshotRegion) return [];
    if (!documentId || screenshotRegion.documentId !== documentId) {
      throw new Error('PDF 截图已失效，请重新截图。');
    }
    const { page, rectPercent } = screenshotRegion;
    return [{ imageIndex: index + 1, page, rectPercent }];
  });
}
