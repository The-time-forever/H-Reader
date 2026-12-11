<script setup>
import { pdfReadingMode } from '../composables/usePdfReadingMode.js';

defineProps({ disabled: Boolean });
</script>

<template>
  <label class="pdf-reading-mode">
    AI 阅读 PDF
    <select v-model="pdfReadingMode" :disabled="disabled">
      <option value="disabled">禁止</option>
      <option value="allowed">允许</option>
      <option value="encouraged">鼓励</option>
    </select>
  </label>
</template>

<style scoped>
.pdf-reading-mode {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  white-space: nowrap;
}

select {
  font: inherit;
  color: inherit;
}
</style>
