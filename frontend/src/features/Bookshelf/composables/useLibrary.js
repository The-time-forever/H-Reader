import { onMounted, ref } from 'vue';

export function useLibrary(bookService) {
  const initialized = ref(false);
  const books = ref([]);
  const loading = ref(false);
  const scanDir = ref('');

  const zoteroDir = ref('');
  const zoteroCandidate = ref('');
  const missingZoteroDir = ref('');
  const zoteroLibrary = ref(null);
  const zoteroError = ref('');
  const zoteroLoading = ref(false);
  const sourceBusy = ref(false);
  const sourceError = ref('');
  let zoteroRequest = 0;
  let scanRequest = 0;

  async function refreshZotero() {
    if (!zoteroDir.value) return;
    const request = ++zoteroRequest;
    zoteroLoading.value = true;
    zoteroError.value = '';
    try {
      const result = await bookService.ReadZoteroLibrary(zoteroDir.value);
      if (request === zoteroRequest) zoteroLibrary.value = result;
    } catch (error) {
      if (request === zoteroRequest) {
        zoteroLibrary.value = null;
        zoteroError.value = error?.message || String(error);
      }
    } finally {
      if (request === zoteroRequest) zoteroLoading.value = false;
    }
  }

  async function openZotero(path) {
    zoteroDir.value = path;
    zoteroLibrary.value = null;
    await refreshZotero();
  }

  async function openFolder(path) {
    ++zoteroRequest;
    zoteroDir.value = '';
    zoteroLibrary.value = null;
    zoteroError.value = '';
    zoteroLoading.value = false;
    scanDir.value = path;

    const request = ++scanRequest;
    loading.value = Boolean(path);
    books.value = [];
    try {
      if (path) {
        const result = await bookService.ScanBooks(path);
        if (request === scanRequest) books.value = result || [];
      }
    } catch (error) {
      if (request === scanRequest && !zoteroDir.value) sourceError.value = error?.message || String(error);
    } finally {
      if (request === scanRequest) loading.value = false;
    }
  }

  async function changeSource(action) {
    if (!initialized.value || sourceBusy.value) return;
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

  async function chooseDir() {
    const path = await changeSource(() => bookService.ChooseDir());
    if (path) await openFolder(path);
  }

  async function chooseZoteroDir() {
    const path = await changeSource(() => bookService.ChooseZoteroDir());
    if (path) zoteroCandidate.value = path;
  }

  async function connectZotero() {
    if (!zoteroCandidate.value) return false;
    const path = await changeSource(() => bookService.ConnectZotero(zoteroCandidate.value));
    if (!path) return false;
    zoteroCandidate.value = path;
    missingZoteroDir.value = '';
    void openZotero(path);
    return true;
  }

  async function useFolderLibrary() {
    const switched = await changeSource(async () => {
      await bookService.UseFolderLibrary();
      return true;
    });
    if (switched) await openFolder(scanDir.value);
  }

  onMounted(async () => {
    try {
      const [folder, connection] = await Promise.all([
        bookService.GetScanDir(),
        bookService.FindZoteroLibrary().catch(() => null),
      ]);
      scanDir.value = folder;
      zoteroCandidate.value = connection?.path || '';
      missingZoteroDir.value = connection?.missingPath || '';
      if (connection?.active) void openZotero(connection.path);
      else void openFolder(folder);
    } catch (error) {
      sourceError.value = error?.message || String(error);
    } finally {
      initialized.value = true;
    }
  });

  return {
    initialized, books, loading, scanDir, chooseDir,
    zoteroDir, zoteroCandidate, missingZoteroDir, zoteroLibrary, zoteroError, zoteroLoading,
    sourceBusy, sourceError, chooseZoteroDir, connectZotero, useFolderLibrary, refreshZotero,
  };
}
