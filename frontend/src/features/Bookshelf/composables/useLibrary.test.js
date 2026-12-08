import test from 'node:test';
import assert from 'node:assert/strict';
import { createRenderer } from 'vue';
import { useLibrary } from './useLibrary.js';

const folder = { id: 'papers', kind: 'folder', name: 'Papers', path: '/papers' };
const zotero = { id: 'zotero', kind: 'zotero', name: 'Zotero', path: '/Zotero' };
const flush = () => new Promise(resolve => setImmediate(resolve));

function mountLibrary(t, service) {
  let library;
  const renderer = createRenderer({
    createComment: () => ({}), insert() {}, remove() {},
    parentNode: () => null, nextSibling: () => null,
  });
  const app = renderer.createApp({
    setup() {
      library = useLibrary(service);
      return () => null;
    },
  });
  app.mount({});
  t.after(() => app.unmount());
  return library;
}

function mockService(entries = [folder, zotero], lastId = '') {
  const reads = [];
  const remembered = [];
  const removed = [];
  const discovered = [];
  return {
    reads, remembered, removed, discovered,
    GetLibraryList: async () => ({ entries, lastId }),
    FindZoteroLibrary: async () => { discovered.push(true); return '/detected-Zotero'; },
    ChooseDir: async () => '',
    AddLibrary: async (kind, path) => ({ id: path, name: path, path, kind }),
    RememberLibrary: async id => { remembered.push(id); },
    RemoveLibrary: async id => { removed.push(id); },
    ScanBooks: async path => [{ path: path + '/paper.pdf' }],
    ReadZoteroLibrary: async path => {
      reads.push(path);
      return { collections: [], pdfs: [] };
    },
  };
}

test('startup opens the recorded library without consulting Zotero discovery', async t => {
  const service = mockService([folder, zotero], folder.id);
  const library = mountLibrary(t, service);
  await flush();
  assert.equal(library.activeLibrary.value.id, folder.id);
  assert.equal(library.books.value[0].path, '/papers/paper.pdf');
  assert.deepEqual(service.discovered, []);
  assert.deepEqual(service.remembered, []);
});

test('adding opens the folder picker directly and saves the identified type without opening', async t => {
  const service = mockService([folder]);
  service.ChooseDir = async () => '/custom-Zotero';
  service.AddLibrary = async (kind, path) => {
    assert.equal(kind, 'auto');
    return { ...zotero, path };
  };
  const library = mountLibrary(t, service);
  await flush();
  assert.deepEqual(service.discovered, []);
  await library.chooseFolder();
  assert.deepEqual(library.libraries.value.map(entry => entry.path), ['/papers', '/custom-Zotero']);
  assert.deepEqual(service.discovered, []);
  assert.equal(library.activeLibrary.value, null);
  assert.deepEqual(service.remembered, []);
});

test('reselecting an old library updates its type in the list without opening it', async t => {
  const pending = { ...zotero, kind: 'pending' };
  const service = mockService([pending, folder]);
  service.ChooseDir = async () => pending.path;
  service.AddLibrary = async () => zotero;
  const library = mountLibrary(t, service);
  await flush();

  await library.chooseFolder();

  assert.deepEqual(library.libraries.value, [zotero, folder]);
  assert.equal(library.activeLibrary.value, null);
  assert.deepEqual(service.reads, []);
});

test('first-run guide completes only after opening a library successfully', async t => {
  const service = mockService();
  service.GetLibraryList = async () => ({ entries: [folder], lastId: '', needsOnboarding: true });
  const library = mountLibrary(t, service);
  await flush();
  assert.equal(library.showOnboarding.value, true);
  await library.openOnboardingFolder();
  assert.equal(library.showOnboarding.value, true);
  await library.openLibrary(folder);
  library.closeLibrary();
  assert.equal(library.showOnboarding.value, false);
});

test('first-run Zotero confirmation saves and opens the library directly', async t => {
  const service = mockService([]);
  service.GetLibraryList = async () => ({ entries: [], lastId: '', needsOnboarding: true });
  const library = mountLibrary(t, service);
  await flush();
  assert.equal(library.onboardingZotero.value, '/detected-Zotero');
  assert.deepEqual(service.reads, []);
  await library.answerZoteroOffer(true);
  assert.equal(library.libraries.value[0].kind, 'zotero');
  assert.equal(library.activeLibrary.value.path, '/detected-Zotero');
  assert.deepEqual(service.reads, ['/detected-Zotero']);
  assert.equal(library.showOnboarding.value, false);
  assert.deepEqual(service.remembered, ['/detected-Zotero']);
});

test('declining the offer and cancelling the directory picker leave the guide open', async t => {
  const service = mockService([]);
  service.GetLibraryList = async () => ({ entries: [], lastId: '', needsOnboarding: true });
  const library = mountLibrary(t, service);
  await flush();
  await library.answerZoteroOffer(false);
  assert.equal(library.onboardingZotero.value, '');
  assert.deepEqual(service.reads, []);
  await library.openOnboardingFolder();
  assert.equal(library.showOnboarding.value, true);
  assert.deepEqual(library.libraries.value, []);
  assert.deepEqual(service.remembered, []);
  service.ChooseDir = async () => '/my-papers';
  service.AddLibrary = async (kind, path) => {
    assert.equal(kind, 'auto');
    return { ...folder, path };
  };
  await library.openOnboardingFolder();
  assert.equal(library.activeLibrary.value.path, '/my-papers');
  assert.deepEqual(service.remembered, [folder.id]);
});

test('returning to the list and cancelling addition preserve the last successful library', async t => {
  const service = mockService();
  const library = mountLibrary(t, service);
  await flush();
  await library.openLibrary(zotero);
  library.closeLibrary();
  await library.chooseFolder();
  assert.equal(library.activeLibrary.value, null);
  assert.equal(library.libraries.value.length, 2);
  assert.deepEqual(service.remembered, [zotero.id]);
  await library.openLibrary(folder);
  assert.deepEqual(service.remembered, [zotero.id, folder.id]);
});

test('a failed restore shows the list and leaves saved records available', async t => {
  const service = mockService([folder, zotero], folder.id);
  service.ScanBooks = async () => { throw Error('Missing directory'); };
  const library = mountLibrary(t, service);
  await flush();
  assert.equal(library.activeLibrary.value, null);
  assert.match(library.sourceError.value, /Missing directory/);
  assert.equal(library.libraries.value.length, 2);
  assert.deepEqual(service.remembered, []);
  await library.removeLibrary(folder.id);
  assert.deepEqual(service.removed, [folder.id]);
  assert.deepEqual(library.libraries.value.map(entry => entry.id), [zotero.id]);
});

test('an unavailable legacy record can be retried as Zotero after reconnecting', async t => {
  const pending = { ...zotero, kind: 'pending' };
  const service = mockService([pending], pending.id);
  service.ResolveLibraryType = async () => { throw Error('Offline'); };
  const library = mountLibrary(t, service);
  await flush();
  assert.equal(library.activeLibrary.value, null);
  assert.equal(library.libraries.value[0].kind, 'pending');
  assert.deepEqual(service.reads, []);

  service.ResolveLibraryType = async () => zotero;
  await library.openLibrary(library.libraries.value[0]);
  assert.equal(library.activeLibrary.value.kind, 'zotero');
  assert.equal(library.libraries.value[0].kind, 'zotero');
  assert.deepEqual(service.reads, [zotero.path]);
});

test('Zotero local API setup only remembers the library after a successful retry', async t => {
  const service = mockService();
  service.ReadZoteroLibrary = async () => ({ localApiSetup: 'disabled' });
  const library = mountLibrary(t, service);
  await flush();
  await library.openLibrary(zotero);
  assert.equal(library.activeLibrary.value.id, zotero.id);
  assert.equal(library.zoteroLibrary.value.localApiSetup, 'disabled');
  assert.deepEqual(service.remembered, []);
  service.ReadZoteroLibrary = async () => ({ collections: [], pdfs: [] });
  await library.openLibrary(zotero);
  assert.deepEqual(service.remembered, [zotero.id]);
});

test('returning to the list discards a late read and does not remember it', async t => {
  const service = mockService();
  let finishRead;
  service.ReadZoteroLibrary = () => new Promise(resolve => { finishRead = resolve; });
  const library = mountLibrary(t, service);
  await flush();
  const pending = library.openLibrary(zotero);
  library.closeLibrary();
  finishRead({ collections: [], pdfs: [] });
  await pending;
  assert.equal(library.activeLibrary.value, null);
  assert.equal(library.loading.value, false);
  assert.deepEqual(service.remembered, []);
});

test('startup keeps onboarding hidden while the configured directory is pending', async t => {
  let resolveDirectory;
  const directory = new Promise(resolve => { resolveDirectory = resolve; });
  const library = mountLibrary(t, {
    ...mockService(),
    GetLibraryList: () => directory,
  });

  await flush();
  assert.equal(library.showOnboarding.value, false);
  assert.equal(library.initialized.value, false);
  resolveDirectory({ entries: [folder], lastId: folder.id });
  await flush();
  assert.equal(library.showOnboarding.value, false);
  assert.equal(library.scanDir.value, '/papers');
  assert.deepEqual(library.books.value, [{ path: '/papers/paper.pdf' }]);
});

test('startup shows onboarding when the saved directory is empty', async t => {
  const service = mockService([]);
  service.GetLibraryList = async () => ({ entries: [], lastId: '', needsOnboarding: true });
  const library = mountLibrary(t, service);

  await flush();
  assert.equal(library.showOnboarding.value, true);
  assert.deepEqual(library.books.value, []);
});

test('startup keeps onboarding hidden when the directory lookup fails', async t => {
  const library = mountLibrary(t, {
    ...mockService(),
    GetLibraryList: async () => { throw new Error('directory lookup failed'); },
  });

  await flush();
  assert.equal(library.showOnboarding.value, false);
  assert.match(library.sourceError.value, /directory lookup failed/);
});

test('a broken Zotero database keeps readable PDFs available through folder mode', async t => {
  const service = mockService();
  service.ReadZoteroLibrary = async () => { throw Error('broken database'); };
  const library = mountLibrary(t, service);
  await flush();
  await library.openLibrary(zotero);
  assert.equal(library.hasZotero.value, true);
  assert.match(library.zoteroError.value, /broken database/);
  assert.deepEqual(service.remembered, []);
  await library.setZoteroMode(false);
  assert.equal(library.zoteroMode.value, false);
  assert.equal(library.books.value[0].path, '/Zotero/paper.pdf');
  assert.deepEqual(service.remembered, [zotero.id]);
});

test('choosing a folder in onboarding preserves the existing Enter bookshelf step', async t => {
  const service = mockService([]);
  service.GetLibraryList = async () => ({ entries: [], needsOnboarding: true });
  service.ChooseDir = async () => '/papers';
  service.AddLibrary = async () => folder;
  const library = mountLibrary(t, service);
  await flush();
  await library.chooseDir();
  assert.equal(library.scanDir.value, '/papers');
  assert.equal(library.showOnboarding.value, true);
  assert.deepEqual(service.remembered, [folder.id]);
});

test('failed switching retains the current bookshelf and the failed saved record', async t => {
  const service = mockService();
  const library = mountLibrary(t, service);
  await flush();
  await library.openLibrary(folder);
  service.ScanBooks = async () => { throw Error('offline'); };
  service.ReadZoteroLibrary = async () => { throw Error('offline'); };
  assert.equal(await library.openLibrary(zotero), false);
  assert.equal(library.activeLibrary.value.id, folder.id);
  assert.equal(library.scanDir.value, folder.path);
  assert.equal(library.libraries.value.length, 2);
  assert.deepEqual(service.remembered, [folder.id]);
});

test('removing the current record clears the view without reopening onboarding', async t => {
  const service = mockService();
  const library = mountLibrary(t, service);
  await flush();
  await library.openLibrary(folder);
  await library.removeLibrary(folder.id);
  assert.equal(library.activeLibrary.value, null);
  assert.deepEqual(library.books.value, []);
  assert.equal(library.scanDir.value, '');
  assert.equal(library.showOnboarding.value, false);
  assert.equal(library.libraries.value.length, 1);
});

test('late Zotero refresh cannot overwrite another library or folder mode', async t => {
  const service = mockService();
  const library = mountLibrary(t, service);
  await flush();
  await library.openLibrary(zotero);
  let resolve;
  service.ReadZoteroLibrary = () => new Promise(done => { resolve = done; });
  const refresh = library.refreshZotero();
  await library.openLibrary(folder);
  resolve({ collections: [{ id: 99 }], pdfs: [] });
  await refresh;
  assert.equal(library.activeLibrary.value.id, folder.id);
  assert.equal(library.zoteroMode.value, false);
  assert.equal(library.zoteroLibrary.value, null);
});
