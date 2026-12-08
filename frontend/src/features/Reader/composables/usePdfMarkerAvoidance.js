import { computed, onBeforeUnmount, onMounted, ref } from 'vue';

export function usePdfMarkerAvoidance() {
  const optionHeld = ref(false);
  const textPointer = ref(null);
  const markersAvoidPointer = computed(() => optionHeld.value || textPointer.value !== null);
  let listeners;

  function onTextPointerDown(event) {
    if (!event.isPrimary || event.button !== 0 || !event.target.closest?.('.textLayer')) return;
    textPointer.value = event.pointerId;
  }

  function endTextPointer(event) {
    if (event.pointerId === textPointer.value) textPointer.value = null;
  }

  function updateOption(event) {
    if (event.key === 'Alt') optionHeld.value = event.altKey;
  }

  function reset() {
    optionHeld.value = false;
    textPointer.value = null;
  }

  onMounted(() => {
    listeners = new AbortController();
    const options = { capture: true, signal: listeners.signal };
    window.addEventListener('keydown', updateOption, options);
    window.addEventListener('keyup', updateOption, options);
    window.addEventListener('pointerup', endTextPointer, options);
    window.addEventListener('pointercancel', endTextPointer, options);
    window.addEventListener('blur', reset, { signal: listeners.signal });
  });
  onBeforeUnmount(() => listeners?.abort());

  return { markersAvoidPointer, onTextPointerDown };
}
