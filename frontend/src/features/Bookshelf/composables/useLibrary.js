import { onMounted, ref } from 'vue';

export function useLibrary(bookService) {
  const initialized = ref(false);
  const showOnboarding = ref(false);
  const libraries = ref([]);
  const activeLibrary = ref(null);
  const onboardingZotero = ref('');
  const books = ref([]);
  const zoteroLibrary = ref(null);
  const loading = ref(false);
  const sourceBusy = ref(false);
  const sourceError = ref('');
  let lastID = '';
  let request = 0;

  async function changeSource(action) {
    if (sourceBusy.value) return;
    sourceBusy.value = true;
    sourceError.value = '';
    try {
      return await action();
    } catch (error) {
      sourceError.value = error?.message || String(error);
    } finally {
      sourceBusy.value = false;
    }
  }

  function closeLibrary() {
    if (sourceBusy.value) return;
    ++request;
    activeLibrary.value = null;
    loading.value = false;
    sourceError.value = '';
  }

  async function openLibrary(entry) {
    if (sourceBusy.value) return;
    const current = ++request;
    sourceError.value = '';
    if (activeLibrary.value?.id !== entry.id) {
      books.value = [];
      zoteroLibrary.value = null;
    }
    activeLibrary.value = entry;
    onboardingZotero.value = '';
    loading.value = true;
    try {
      if (entry.kind === 'pending') {
        const resolved = await bookService.ResolveLibraryType(entry.id);
        if (current !== request) return;
        libraries.value = libraries.value.map(item => item.id === resolved.id ? resolved : item);
        activeLibrary.value = resolved;
        entry = resolved;
      }
      if (entry.kind === 'zotero') {
        const result = await bookService.ReadZoteroLibrary(entry.path);
        if (current !== request) return;
        zoteroLibrary.value = result;
        if (result.localApiSetup) return;
      } else {
        const result = await bookService.ScanBooks(entry.path);
        if (current !== request) return;
        books.value = result || [];
      }

      if (lastID !== entry.id) {
        sourceBusy.value = true;
        try {
          await bookService.RememberLibrary(entry.id);
          lastID = entry.id;
          showOnboarding.value = false;
        } finally {
          sourceBusy.value = false;
        }
      }
    } catch (error) {
      if (current !== request) return;
      closeLibrary();
      sourceError.value = '无法打开书库「' + entry.name + '」：' + (error?.message || String(error));
    } finally {
      if (current === request) loading.value = false;
    }
  }

  async function addLibrary(kind, path) {
    const entry = await bookService.AddLibrary(kind, path);
    const index = libraries.value.findIndex(item => item.id === entry.id);
    if (index === -1) {
      libraries.value.push(entry);
    } else {
      libraries.value[index] = entry;
    }
    return entry;
  }

  async function answerZoteroOffer(confirmed) {
    const path = onboardingZotero.value;
    onboardingZotero.value = '';
    if (confirmed && path && showOnboarding.value && !activeLibrary.value) {
      const selected = await changeSource(() => addLibrary('zotero', path));
      if (selected) await openLibrary(selected);
    }
  }

  async function openOnboardingFolder() {
    const selected = await chooseFolder();
    if (selected) await openLibrary(selected);
  }

  async function discoverOnboardingZotero() {
    const path = await bookService.FindZoteroLibrary().catch(() => '') ||
      libraries.value.find(entry => entry.kind === 'zotero')?.path;
    if (path && showOnboarding.value && !activeLibrary.value && !sourceBusy.value) {
      onboardingZotero.value = path;
    }
  }

  const chooseFolder = () => changeSource(async () => {
    const path = await bookService.ChooseDir();
    if (path) return addLibrary('auto', path);
  });

  const removeLibrary = id => changeSource(async () => {
    await bookService.RemoveLibrary(id);
    libraries.value = libraries.value.filter(entry => entry.id !== id);
    if (lastID === id) lastID = '';
  });

  onMounted(async () => {
    try {
      const saved = await bookService.GetLibraryList();
      libraries.value = saved.entries || [];
      lastID = saved.lastId;
      showOnboarding.value = Boolean(saved.needsOnboarding);
      const previous = libraries.value.find(entry => entry.id === lastID);
      if (previous) void openLibrary(previous);
      else if (showOnboarding.value) {
        void discoverOnboardingZotero();
      }
    } catch (error) {
      sourceError.value = error?.message || String(error);
    } finally {
      initialized.value = true;
    }
  });

  return {
    initialized, showOnboarding, libraries, activeLibrary, books, zoteroLibrary,
    loading, sourceBusy, sourceError, chooseFolder, openLibrary, closeLibrary, removeLibrary,
    onboardingZotero, answerZoteroOffer, openOnboardingFolder,
  };
}
