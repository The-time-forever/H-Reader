<template>
  <div class="library-view">
    <p v-if="sourceError" role="alert">{{ sourceError }}</p>
    <OnboardingGuide v-if="initialized && !activeLibrary" :visible="showOnboarding" :has-api-key="hasApiKey"
      :busy="sourceBusy" @settings-opened="openSettings" @open-folder="openOnboardingFolder">
      <LibraryList v-if="!showOnboarding" :entries="libraries" :busy="sourceBusy" @add="chooseFolder"
        @open="openLibrary" @remove="removeLibrary" />
    </OnboardingGuide>

    <template v-else-if="initialized">
      <!-- API Key 未设置提示 -->
      <div v-if="!hasApiKey" class="api-key-warning">
        <span class="warning-icon">⚠️</span>
        <div class="warning-content">
          <strong>API Key 未配置</strong>
          <span>AI 对话功能暂时不可用。</span>
          <button class="btn-link" @click="openSettings">立即设置</button>
        </div>
      </div>

      <div class="folder-bar">
        <button type="button" class="folder-btn" :disabled="sourceBusy" @click="closeLibrary">{{ returnLabel }}</button>
        <div class="folder-path" :title="activeLibrary.path">{{ activeLibrary.name }} · {{ activeLibrary.path }}</div>
        <div class="library-tools">
          <button type="button" :disabled="loading || sourceBusy" @click="openLibrary(activeLibrary)">刷新</button>
        </div>
      </div>

      <div v-if="loading" class="loading-state">{{ zoteroMode ? '正在读取 Zotero 文库…' : '正在扫描书籍…' }}</div>
      <section v-else-if="zoteroMode && zoteroLibrary?.localApiSetup" class="zotero-setup"
        aria-labelledby="zotero-setup-title">
        <h2 id="zotero-setup-title">让 H-Reader 在 Zotero 运行时读取文库</h2>
        <p v-if="zoteroLibrary.localApiSetup === 'unavailable'">H-Reader 暂时无法连接 Zotero。请确认 Zotero 正在运行。</p>
        <p v-else>Zotero 正在使用文库。开启本地通信后，H-Reader 就能继续读取集合。</p>
        <ol>
          <li>在 Zotero 中打开「设置 → 高级」。</li>
          <li>勾选「允许此计算机上的其他应用与 Zotero 通信」。</li>
          <li>回到 H-Reader 点击「重试」。</li>
        </ol>
        <div class="zotero-setup-actions">
          <button type="button" class="folder-btn" :disabled="sourceBusy" @click="openLibrary(activeLibrary)">重试</button>
          <button type="button" class="btn-link" :disabled="sourceBusy" @click="closeLibrary">{{ returnLabel }}</button>
        </div>
      </section>

      <div v-else class="library-layout">
        <nav class="folder-nav" aria-label="书架目录">
          <button type="button" :aria-current="!activeFolder ? 'true' : undefined"
            @click="activeFolder = ''">全部 PDF</button>
          <div v-for="folder in visibleFolders" :key="folder.path" class="folder-row"
            :style="{ paddingInlineStart: (folder.ancestors.length) * 12 + 'px' }">
            <button v-if="folder.hasChildren" type="button" class="folder-toggle"
              :aria-expanded="expandedFolders.has(folder.path)" :aria-label="folder.name + '的子目录'"
              @click="toggleFolder(folder.path)">{{ expandedFolders.has(folder.path) ? '▾' : '▸' }}</button>
            <span v-else class="folder-toggle"></span>
            <button type="button" :title="folder.label"
              :aria-current="activeFolder === folder.path ? 'true' : undefined"
              @click="activeFolder = folder.path">{{ folder.name }}</button>
          </div>
        </nav>

        <section class="library-results" aria-label="书架结果">
          <div class="library-tools">
            <input v-model="query" type="search" :aria-label="searchLabel" :placeholder="searchLabel">
            <label><input v-model="searchAll" type="checkbox"> 搜索全书架</label>
            <button type="button" :aria-pressed="listView" @click="listView = !listView">列表视图</button>
          </div>
          <p class="location" aria-live="polite">
            {{ searchingEverywhere ? '全部 PDF' : activeFolderLabel }} · {{ visibleBooks.length }} 份
          </p>
          <p v-if="zoteroMode && zoteroLibrary?.missing" class="location">
            文库中有 {{ zoteroLibrary.missing }} 份 PDF 缺少本地文件
          </p>
          <BookGrid v-if="visibleBooks.length" :books="visibleBooks" :cover-cache="previewCache" :list-view="listView" :show-item-title="zoteroMode" @select="selectBook" />
          <p v-else class="empty-msg">
            {{ searchTerm ? '没有匹配的 PDF' : zoteroMode ? '这里没有可打开的 PDF' : books.length ? '此目录下没有 PDF，可展开查看子目录' : '扫描目录中没有 PDF' }}
          </p>
        </section>
      </div>
    </template>
    <div v-else class="loading-state">正在加载书架…</div>
  </div>
</template>

<script setup>
import { computed, ref, shallowRef, watch } from 'vue';
import { useLibrary } from './composables';
import { BookService } from '../../../bindings/hreader/services/book';
import { BookGrid } from './components';
import { confirm } from '../../composables/useToast';
import LibraryList from './components/LibraryList.vue';
import OnboardingGuide from './OnboardingGuide.vue';

const {
  initialized, showOnboarding, libraries, activeLibrary, books, zoteroLibrary,
  loading, sourceBusy, sourceError, chooseFolder, openLibrary, closeLibrary, removeLibrary,
  onboardingZotero, answerZoteroOffer, openOnboardingFolder,
} = useLibrary(BookService);

watch(onboardingZotero, async path => {
  if (!path) return;
  const confirmed = await confirm({
    title: '发现 Zotero 文库',
    message: `是否打开这个 Zotero 文库？\n${path}`,
    icon: '📚',
    confirmText: '打开 Zotero',
    cancelText: '稍后',
  });
  if (onboardingZotero.value === path) await answerZoteroOffer(confirmed);
});

const zoteroMode = computed(() => activeLibrary.value?.kind === 'zotero');
const returnLabel = computed(() => showOnboarding.value ? '返回导览' : '返回书库列表');
const scanDir = computed(() => activeLibrary.value?.path || '');

const previewCache = shallowRef(new Map());
watch([books, zoteroLibrary], () => {
  previewCache.value = new Map();
});

const activeFolder = ref('');
const expandedFolders = ref(new Set());
const query = ref('');
const searchAll = ref(false);
const listView = ref(false);
const searchTerm = computed(() => query.value.trim().toLowerCase());
const searchingEverywhere = computed(() => Boolean(searchTerm.value && searchAll.value));

const searchLabel = computed(() => zoteroMode.value ? '搜索 Zotero 标题或文件名' : '搜索 PDF 文件名');

watch(() => activeLibrary.value?.id, () => {
  activeFolder.value = '';
  expandedFolders.value = new Set();
  query.value = '';
  searchAll.value = false;
});

const fileBooks = computed(() => {
  // Use the native path separator so Unix filenames can contain backslashes.
  const separator = books.value[0]?.path.startsWith('/') ? '/' : '\\';
  const normalizedRoot = separator === '/' ? scanDir.value : scanDir.value.replaceAll('/', separator);
  const root = normalizedRoot.endsWith(separator) ? normalizedRoot : normalizedRoot + separator;
  return books.value.map(book => {
    const pathParts = book.path.split(separator);
    const filename = pathParts.at(-1);
    const parts = book.path.startsWith(root) ? book.path.slice(root.length).split(separator).slice(0, -1) : [];
    return { book, parts, folder: parts.join('/'), filename };
  });
});

const fileFolders = computed(() => {
  const entries = new Map();
  for (const { parts } of fileBooks.value) {
    parts.forEach((name, index) => {
      const ancestors = parts.slice(0, index).map((_, depth) => parts.slice(0, depth + 1).join('/'));
      const path = parts.slice(0, index + 1).join('/');
      entries.set(path, { name, path, label: path, ancestors, hasChildren: index < parts.length - 1 || entries.get(path)?.hasChildren });
    });
  }
  return [...entries.values()];
});

const unfiled = 'zotero:unfiled';
const zoteroFolders = computed(() => {
  const children = new Map();
  for (const collection of zoteroLibrary.value?.collections || []) {
    if (!children.has(collection.parentId)) children.set(collection.parentId, []);
    children.get(collection.parentId).push(collection);
  }

  const entries = [{ name: '未归类', path: unfiled, label: '未归类', ancestors: [], hasChildren: false }];
  function append(parentId, ancestors, names) {
    for (const collection of children.get(parentId) || []) {
      const path = String(collection.id);
      const labels = [...names, collection.name];
      entries.push({
        path, name: collection.name, label: labels.join(' › '), ancestors,
        hasChildren: children.has(collection.id),
      });
      append(collection.id, [...ancestors, path], labels);
    }
  }
  append(0, [], []);
  return entries;
});

const folders = computed(() => zoteroMode.value ? zoteroFolders.value : fileFolders.value);
const folderByPath = computed(() => new Map(folders.value.map(folder => [folder.path, folder])));
const activeFolderLabel = computed(() => folderByPath.value.get(activeFolder.value)?.label || '全部 PDF');
watch(folders, () => {
  if (!folderByPath.value.has(activeFolder.value)) activeFolder.value = '';
});

const visibleFolders = computed(() => folders.value.filter(folder =>
  folder.ancestors.every(path => expandedFolders.value.has(path))
));

function toggleFolder(path) {
  const expanded = expandedFolders.value;
  if (expanded.has(path)) expanded.delete(path);
  else expanded.add(path);
}

const libraryBooks = computed(() => {
  if (!zoteroMode.value) {
    return fileBooks.value.map(entry => ({ ...entry, folderIds: [entry.folder] }));
  }
  return (zoteroLibrary.value?.pdfs || []).map(({ book, filename, collectionIds }) => {
    const folderIds = collectionIds.map(String).filter(path => folderByPath.value.has(path));
    if (!folderIds.length) folderIds.push(unfiled);
    const labels = folderIds.map(path => folderByPath.value.get(path).label);
    return { book, filename, folderIds, folder: labels.join(' · ') };
  });
});

const visibleBooks = computed(() => libraryBooks.value.filter(({ book, folderIds, filename }) => {
  const inScope = !activeFolder.value || searchingEverywhere.value || folderIds.some(path =>
    path === activeFolder.value ||
    (searchTerm.value && folderByPath.value.get(path)?.ancestors.includes(activeFolder.value))
  );
  return inScope && (filename.toLowerCase().includes(searchTerm.value) ||
    (zoteroMode.value && book.title.toLowerCase().includes(searchTerm.value)));
}));

const props = defineProps({
  /** API Key 是否已设置 */
  hasApiKey: {
    type: Boolean,
    default: false
  }
});

const emit = defineEmits(['select', 'settings-opened']);

const openSettings = () => emit('settings-opened');

/**
 * 选择图书并触发事件
 * @param {Object} book - 选中的图书记录
 */
const selectBook = (book) => {
  emit('select', book);
};

</script>

<style scoped>
/* --- 书架样式 --- */
.library-view { 
  height: 100%; 
  min-height: 0;
  overflow-y: auto; 
  padding: 24px 30px 30px; 
  background: var(--bg-color);
  box-sizing: border-box;
}

/* --- API Key 未设置提示条 --- */
.api-key-warning {
  display: flex;
  gap: 12px;
  padding: 14px 18px;
  margin-bottom: 16px;
  border-radius: 10px;
  background: rgba(255, 193, 7, 0.12);
  border: 1px solid rgba(255, 193, 7, 0.3);
  align-items: flex-start;
}

.warning-icon {
  font-size: 20px;
  flex-shrink: 0;
  line-height: 1.5;
}

.warning-content {
  flex: 1;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  font-size: 14px;
  color: var(--text-primary);
  line-height: 1.5;
}

.warning-content strong {
  font-weight: 600;
  color: #d48806;
}

.btn-link {
  padding: 4px 12px;
  border: none;
  background: transparent;
  color: var(--accent-color);
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
  text-decoration: underline;
  transition: opacity 0.2s;
}

.btn-link:hover {
  opacity: 0.8;
}

.folder-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 16px;
  margin-bottom: 20px;
  padding: 12px 16px;
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.78);
  border: 1px solid rgba(0, 0, 0, 0.06);
  box-shadow: var(--shadow-sm);
  backdrop-filter: blur(10px);
}

.folder-path {
  flex: 1;
  min-width: 0;
  font-size: 13px;
  color: var(--text-secondary);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.folder-btn {
  flex-shrink: 0;
  min-width: 96px;
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: none;
  height: 34px;
  padding: 0 14px;
  border-radius: 8px;
  background: var(--accent-color);
  color: white;
  font-size: 13px;
  line-height: 1;
  white-space: nowrap;
  word-break: keep-all;
  cursor: pointer;
  transition: transform 0.15s ease, opacity 0.15s ease, box-shadow 0.15s ease;
  box-shadow: 0 4px 10px rgba(0, 122, 204, 0.18);
}

.folder-btn:hover {
  transform: translateY(-1px);
  opacity: 0.95;
}

.folder-btn:active {
  transform: translateY(0);
}

.zotero-setup {
  border: 1px solid var(--accent-color);
  border-radius: 12px;
  padding: 14px 16px;
  margin-bottom: 16px;
  background: var(--bg-color);
  color: var(--text-primary);
  font-size: 14px;
  line-height: 1.6;
}
.zotero-setup-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}
.zotero-setup p { margin: 0; }
.zotero-setup { max-width: 640px; }
.zotero-setup h2 { font-size: 16px; margin: 0 0 6px; }
.zotero-setup ol { margin: 10px 0 14px; padding-inline-start: 24px; }

.library-layout { display: grid; grid-template-columns: minmax(130px, 23%) minmax(0, 1fr); gap: 20px; }
.folder-nav { border-inline-end: 1px solid #ddd; padding-inline-end: 12px; }
.folder-row { display: flex; align-items: center; margin-block-start: 4px; }
.folder-nav button, .library-tools button {
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--text-primary);
  text-align: start;
  cursor: pointer;
  padding: 6px;
}
.folder-row button:not(.folder-toggle) { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.folder-toggle { width: 24px; flex: 0 0 24px; }
.folder-nav button:hover, .library-tools button:hover,
.folder-nav [aria-current="true"], .library-tools [aria-pressed="true"] {
  border-color: var(--accent-color);
  color: var(--accent-color);
}
.library-tools { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
.library-tools > input { min-width: 120px; flex: 1; padding: 8px; border: 1px solid #aaa; border-radius: 6px; }
.library-tools label, .location { font-size: 13px; color: var(--text-secondary); }
.location { overflow-wrap: anywhere; }
@media (max-width: 560px) {
  .library-layout { grid-template-columns: minmax(0, 1fr); }
  .folder-nav { border-inline-end: none; max-height: 130px; overflow-y: auto; }
}

.empty-msg {
  text-align: center;
  color: var(--text-secondary);
  margin-top: 48px;
}

.loading-state {
  text-align: center;
  color: var(--text-secondary);
  margin-top: 100px;
}
</style>
