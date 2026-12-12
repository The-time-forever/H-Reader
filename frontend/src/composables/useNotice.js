import { preferences } from '../preferences.js';
import { readonly, shallowRef } from 'vue';

const currentNotice = shallowRef(null);
const shownCounts = new Map();
let timer;

export const notice = readonly(currentNotice);

export function showNotice(message, { duration = 4000, once, key = once, limit = 1 } = {}) {
  if (key) {
    const storageKey = `hreader.notice.${key}`;
    let count = shownCounts.get(storageKey) ?? 0;
    try {
      count = Math.max(count, Number.parseInt(preferences.getItem(storageKey), 10) || 0);
    } catch {
      // Keep the current session's count when storage is unavailable.
    }
    if (count >= limit) return;
    shownCounts.set(storageKey, ++count);
    try {
      preferences.setItem(storageKey, String(count));
    } catch {
      // The session count still limits repeated notices.
    }
  }

  clearTimeout(timer);
  currentNotice.value = { message };
  timer = setTimeout(() => { currentNotice.value = null; }, duration);
}
