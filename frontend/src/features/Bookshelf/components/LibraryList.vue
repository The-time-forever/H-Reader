<template>
  <section class="saved-libraries" aria-labelledby="library-title">
    <header>
      <h2 id="library-title">书库</h2>
      <button type="button" class="primary" :disabled="busy" @click="$emit('add')">
        添加书库
      </button>
    </header>

    <p v-if="!entries.length" class="empty">添加 PDF 文件夹或 Zotero 文库，开始阅读。</p>
    <ul v-if="entries.length">
      <li v-for="entry in entries" :key="entry.id">
        <button type="button" class="entry" :disabled="busy" @click="$emit('open', entry)">
          <strong>{{ entry.name }}</strong>
          <span>{{ kindLabels[entry.kind] }} · {{ entry.path }}</span>
        </button>
        <button type="button" :aria-label="'移除书库记录：' + entry.name" :disabled="busy"
          @click="$emit('remove', entry.id)">移除</button>
      </li>
    </ul>
  </section>
</template>

<script setup>
defineProps({ entries: Array, busy: Boolean });
defineEmits(['add', 'open', 'remove']);
const kindLabels = { zotero: 'Zotero', folder: 'PDF 文件夹', pending: '类型待识别' };
</script>

<style scoped>
.saved-libraries { max-width: 720px; margin-inline: auto; }
.saved-libraries header, li { display: flex; align-items: center; gap: 12px; }
.saved-libraries header { justify-content: space-between; margin-bottom: 14px; }
h2 { margin: 0; font-size: 22px; }
ul { list-style: none; padding: 0; margin: 0; display: grid; gap: 10px; }
li { background: var(--header-bg); border: 1px solid var(--border-color); border-radius: 10px; padding: 6px 12px 6px 6px; }
button {
  border: 1px solid var(--border-color);
  border-radius: 8px;
  background: var(--header-bg);
  color: var(--text-primary);
  font: inherit;
  font-size: 13px;
  padding: 6px 12px;
  cursor: pointer;
}
button:disabled { opacity: 0.55; cursor: default; }
button.primary { color: white; background: var(--accent-color); }
button.entry {
  flex: 1;
  min-width: 0;
  display: grid;
  gap: 2px;
  text-align: start;
  border-color: transparent;
}
button.entry:hover:not(:disabled) { background: var(--bg-color); }
button.entry span, .empty { color: var(--text-secondary); overflow-wrap: anywhere; }
button.entry strong { font-size: 15px; }
</style>
