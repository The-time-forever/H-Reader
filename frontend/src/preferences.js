// Read legacy WebView values only until the native store has initialized.
let values;
let persist;
let pending = Promise.resolve();

export async function initializePreferences(service) {
  const legacy = {};
  try {
    for (const key of Object.keys(localStorage)) {
      if (key.startsWith('hreader.notice.') ||
          ['hreader.pdfReadingMode', 'hreader.sidebarSendShortcut', 'hreader.proactivePdfReading'].includes(key)) {
        legacy[key] = localStorage.getItem(key);
      }
    }
  } catch (error) {
    console.warn('无法读取旧版偏好', error);
  }
  values = await service.Initialize(legacy);
  persist = service.Save;
}

export const preferences = {
  getItem(key) {
    return values ? values[key] ?? null : localStorage.getItem(key);
  },
  setItem(key, value) {
    if (!values) return localStorage.setItem(key, value);
    values[key] = value;
    const snapshot = { ...values };
    pending = pending.then(() => persist(snapshot)).catch(error => {
      console.error('保存偏好失败', error);
    });
    return pending;
  },
};
