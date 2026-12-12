import { preferences } from '../preferences.js';
import { computed, ref, watch } from 'vue';

const storageKey = 'hreader.pdfReadingMode';
const saved = preferences.getItem(storageKey);
const initialMode = ['disabled', 'allowed', 'encouraged'].includes(saved)
  ? saved
  : preferences.getItem('hreader.proactivePdfReading') === 'true' ? 'encouraged' : 'allowed';

export const pdfReadingMode = ref(initialMode);
export const pdfToolsEnabled = computed(() => pdfReadingMode.value !== 'disabled');
export const proactivePdfReading = computed(() => pdfReadingMode.value === 'encouraged');

watch(pdfReadingMode, mode => {
  preferences.setItem(storageKey, mode);
});
