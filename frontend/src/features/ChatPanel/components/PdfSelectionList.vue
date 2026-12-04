<template>
  <div v-if="anchors.length" class="selection-list" :class="{ 'compact-list': compact }">
    <PdfSelectionCard
      v-for="(anchor, index) in anchors"
      :key="`${index}-${JSON.stringify(anchor)}`"
      :anchor="anchor"
      :compact="compact"
      :removable="removable"
      @remove="$emit('remove', index)"
    />
  </div>
</template>

<script setup>
import PdfSelectionCard from './PdfSelectionCard.vue';

defineProps({
  anchors: { type: Array, default: () => [] },
  compact: { type: Boolean, default: false },
  removable: { type: Boolean, default: false },
});
defineEmits(['remove']);
</script>

<style scoped>
.selection-list { display: grid; gap: 6px; min-width: 0; }
.compact-list { margin: 8px 10px 0; }
.compact-list :deep(.pdf-selection.compact) { margin: 0; }
</style>
