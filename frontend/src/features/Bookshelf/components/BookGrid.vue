<template>
  <div class="book-grid" :class="{ 'list-view': listView }">
    <div v-for="{ book, folder, filename } in books" :key="book.id" class="book-card"
      role="button" tabindex="0" :aria-label="folder ? folder + '/' + filename : filename"
      :aria-pressed="selected?.has(book.path)"
      @click="selected && $emit('toggle', book)"
      @contextmenu.prevent="openMenu($event, book)"
      @dblclick="!selected && $emit('select', book)"
      @keydown.enter.prevent="$emit(selected ? 'toggle' : 'select', book)"
      @keydown.space.prevent="$emit(selected ? 'toggle' : 'select', book)">
      <input v-if="selected" class="selection" type="checkbox" tabindex="-1" aria-hidden="true" :checked="selected.has(book.path)">
      <BookCover v-if="!listView" :path="book.path" :cache="coverCache" />
      <div class="book-meta">
        <div class="title" :title="filename">{{ listView && !showItemTitle ? filename : book.title }}</div>
        <div v-if="listView && showItemTitle && book.title !== filename" class="book-folder">{{ filename }}</div>
        <div class="book-folder" :title="folder">{{ folder || '扫描根目录' }}</div>
      </div>
    </div>
  </div>
  <Teleport to="body">
    <div v-if="menu" class="menu-layer" @click="menu = null" @contextmenu.prevent="menu = null" @keydown.esc="menu = null">
      <button ref="menuButton" type="button" :style="{ left: menu.x + 'px', top: menu.y + 'px' }"
        @click="$emit('export', menu.book)">导出阅读数据</button>
    </div>
  </Teleport>
</template>

<script setup>
import { nextTick, ref } from 'vue';
import BookCover from './BookCover.vue';

const menu = ref(null);
const menuButton = ref(null);
function openMenu(event, book) {
  menu.value = { book, x: Math.min(event.clientX, window.innerWidth - 170), y: Math.min(event.clientY, window.innerHeight - 52) };
  nextTick(() => menuButton.value?.focus());
}
defineProps({
  selected: { type: Set, default: null },
  books: { type: Array, required: true },
  coverCache: { type: Map, required: true },
  showItemTitle: { type: Boolean, default: false },
  listView: { type: Boolean, default: false },
});

defineEmits(['select', 'toggle', 'export']);
</script>

<style scoped>
.book-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
  gap: 25px;
}

.menu-layer { position: fixed; inset: 0; z-index: 5000; }
.menu-layer button {
  position: absolute; padding: 12px 24px; background: white; color: #203047;
  cursor: pointer; border: 1px solid #d9e1ea; border-radius: 8px; box-shadow: 0 3px 16px #20304720;
}
.menu-layer button:hover { background: #eff5ff; }
.selection { position: absolute; top: 6px; left: 6px; z-index: 1; pointer-events: none; }
.book-card[aria-pressed="true"] { border-color: var(--accent-color); background: #eff5ff; }
.book-card {
  position: relative;
  background: white;
  border-radius: 12px;
  padding: 15px;
  cursor: pointer;
  transition: transform 0.2s, box-shadow 0.2s;
  border: 1px solid transparent;
  display: flex;
  flex-direction: column;
  align-items: center;
  box-shadow: var(--shadow-sm);
}

.book-card:hover {
  transform: translateY(-5px);
  box-shadow: var(--shadow-md);
  border-color: var(--accent-color);
}

.book-meta {
  text-align: center;
  width: 100%;
}

.title {
  font-size: 14px;
  font-weight: 500;
  color: var(--text-primary);
  word-break: break-all;
  display: -webkit-box;
  line-clamp: 2;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.book-folder {
  margin-top: 4px;
  color: var(--text-secondary);
  font-size: 12px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.list-view { grid-template-columns: minmax(0, 1fr); gap: 6px; }
.list-view .book-card:hover { transform: none; }
.list-view .book-meta { text-align: start; }
.list-view .title, .list-view .book-folder { display: block; white-space: normal; overflow-wrap: anywhere; }
</style>
