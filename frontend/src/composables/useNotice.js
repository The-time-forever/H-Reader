import { readonly, shallowRef } from 'vue';

const currentNotice = shallowRef(null);
const seen = new Set();
let timer;

export const notice = readonly(currentNotice);

export function showNotice(message, { duration = 4000, once } = {}) {
  if (once) {
    const key = `hreader.notice.${once}`;
    if (seen.has(key)) return;
    seen.add(key);
    try {
      if (localStorage.getItem(key) === '1') return;
      localStorage.setItem(key, '1');
    } catch {
      // Keep deduplication for the current session if persistent storage is unavailable.
    }
  }

  clearTimeout(timer);
  currentNotice.value = { message };
  timer = setTimeout(() => { currentNotice.value = null; }, duration);
}
