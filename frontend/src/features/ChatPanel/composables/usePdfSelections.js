import { shallowRef } from 'vue';

export function usePdfSelections() {
  const anchors = shallowRef([]);
  const add = anchor => { anchors.value = [...anchors.value, anchor]; };
  const remove = index => { anchors.value = anchors.value.filter((_, i) => i !== index); };
  const clear = () => { anchors.value = []; };
  return { anchors, add, remove, clear };
}
