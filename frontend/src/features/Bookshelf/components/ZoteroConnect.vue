<template>
  <div class="zotero-connect">
    <p v-if="missingPath" role="status">上次连接的 Zotero 目录不可用：{{ missingPath }}</p>
    <p v-if="canConnect" :title="candidate" role="status">Zotero 文库：{{ candidate }}</p>
    <div class="zotero-actions">
      <button v-if="canConnect" class="connect-button" type="button" :disabled="busy" @click="$emit('connect')">
        连接 Zotero
      </button>
      <button type="button" :disabled="busy" @click="$emit('choose')">
        {{ activePath ? '更改 Zotero 数据目录' : '选择 Zotero 数据目录' }}
      </button>
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue';

const props = defineProps({ candidate: String, activePath: String, missingPath: String, busy: Boolean });
const canConnect = computed(() => props.candidate && props.candidate !== props.activePath);
defineEmits(['connect', 'choose']);
</script>

<style scoped>
.zotero-connect { margin-block: 12px 16px; }
.zotero-connect p {
  margin: 0 0 8px;
  color: var(--text-secondary);
  font-size: 13px;
  overflow-wrap: anywhere;
}
.zotero-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.zotero-actions button {
  padding: 7px 12px;
  border: 1px solid var(--border-color);
  border-radius: 8px;
  background: var(--bg-color);
  color: var(--text-primary);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
}
.zotero-actions button:disabled { cursor: default; opacity: 0.5; }
.zotero-actions .connect-button { background: var(--accent-color); color: white; }
</style>
