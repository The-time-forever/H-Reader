import { ref, watch } from 'vue';

const storageKey = 'hreader.sidebarSendShortcut';

export const sidebarSendShortcut = ref(
  localStorage.getItem(storageKey) === 'modified-enter' ? 'modified-enter' : 'enter',
);

watch(sidebarSendShortcut, value => {
  localStorage.setItem(storageKey, value);
});
