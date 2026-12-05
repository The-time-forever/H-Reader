export async function readPdfTextItems(page, options) {
  // WKWebView supports stream readers even when async stream iteration is unavailable.
  const reader = page.streamTextContent(options).getReader();
  const items = [];
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) return items;
      items.push(...value.items);
    }
  } finally {
    reader.releaseLock();
  }
}
