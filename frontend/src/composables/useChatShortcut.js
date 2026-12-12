import { preferences } from '../preferences.js';
import { ref, watch } from 'vue';

const storageKey = 'hreader.sidebarSendShortcut';

export const sidebarSendShortcut = ref(
  preferences.getItem(storageKey) === 'modified-enter' ? 'modified-enter' : 'enter',
);

watch(sidebarSendShortcut, value => {
  preferences.setItem(storageKey, value);
});
