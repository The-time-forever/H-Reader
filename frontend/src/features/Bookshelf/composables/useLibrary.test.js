import test from 'node:test';
import assert from 'node:assert/strict';
import { createRenderer } from 'vue';
import { useLibrary } from './useLibrary.js';

const flush = async () => {
  for (let index = 0; index < 20; index++) await Promise.resolve();
};

function mountLibrary(service) {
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
  return { library, app };
}

function mockService(root = '/Zotero') {
  const reads = [];
  return {
    reads,
    GetScanDir: async () => root,
    ChooseDir: async () => '/papers',
    ScanBooks: async dir => [{ path: `${dir}/paper.pdf` }],
    HasZoteroLibrary: async dir => dir === '/Zotero',
    ReadZoteroLibrary: async dir => {
      reads.push(dir);
      return { collections: [{ id: 1, name: 'Papers' }], pdfs: [] };
    },
  };
}

test('startup automatically opens detected Zotero library and permits manual folder mode', async t => {
  const service = mockService();
  const { library, app } = mountLibrary(service);
  t.after(() => app.unmount());
  await flush();
  assert.equal(library.hasZotero.value, true);
  assert.equal(library.zoteroMode.value, true);
  assert.deepEqual(service.reads, ['/Zotero']);
  assert.equal(library.zoteroLibrary.value.collections[0].name, 'Papers');
  await library.setZoteroMode(false);
  assert.equal(library.zoteroMode.value, false);
  assert.equal(library.hasZotero.value, true);
  await library.setZoteroMode(true);
  assert.equal(library.zoteroMode.value, true);
});

test('folder selection and explicit reload select mode for the current directory', async t => {
  const service = mockService();
  const { library, app } = mountLibrary(service);
  t.after(() => app.unmount());
  await flush();
  await library.chooseDir();
  assert.equal(library.scanDir.value, '/papers');
  assert.equal(library.zoteroMode.value, false);
  assert.equal(library.zoteroLibrary.value, null);
  await library.loadLibrary('/Zotero');
  assert.equal(library.scanDir.value, '/Zotero');
  assert.equal(library.zoteroMode.value, true);
  assert.equal(service.reads.at(-1), '/Zotero');
});

test('late Zotero read cannot restore the mode or data after changing folders', async t => {
  const service = mockService('/papers');
  const { library, app } = mountLibrary(service);
  t.after(() => app.unmount());
  await flush();
  let finishRead;
  service.ReadZoteroLibrary = () => new Promise(resolve => { finishRead = resolve; });
  const firstLoad = library.loadLibrary('/Zotero');
  await flush();
  assert.equal(library.zoteroMode.value, true);
  await library.loadLibrary('/papers');
  finishRead({ collections: [{ name: 'Stale' }] });
  await firstLoad;
  assert.equal(library.zoteroMode.value, false);
  assert.equal(library.zoteroLibrary.value, null);
  assert.equal(library.loading.value, false);
});

test('startup keeps onboarding hidden while the configured directory is pending', async t => {
  let resolveDirectory;
  const directory = new Promise(resolve => { resolveDirectory = resolve; });
  const { library, app } = mountLibrary({
    ...mockService(),
    GetScanDir: () => directory,
  });
  t.after(() => app.unmount());

  await flush();
  assert.equal(library.showOnboarding.value, false);
  resolveDirectory('/papers');
  await flush();
  assert.equal(library.showOnboarding.value, false);
  assert.equal(library.scanDir.value, '/papers');
  assert.deepEqual(library.books.value, [{ path: '/papers/paper.pdf' }]);
});

test('startup shows onboarding when the saved directory is empty', async t => {
  const { library, app } = mountLibrary(mockService(''));
  t.after(() => app.unmount());

  await flush();
  assert.equal(library.showOnboarding.value, true);
  assert.deepEqual(library.books.value, []);
});

test('startup keeps onboarding hidden when the directory lookup fails', async t => {
  const { library, app } = mountLibrary({
    ...mockService(),
    GetScanDir: async () => { throw new Error('directory lookup failed'); },
  });
  t.after(() => app.unmount());

  await flush();
  assert.equal(library.showOnboarding.value, false);
});
