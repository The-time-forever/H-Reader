import test from 'node:test';
import assert from 'node:assert/strict';
import { createRenderer } from 'vue';
import { useLibrary } from './useLibrary.js';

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

function mockService({ folder = '/papers', connection = {} } = {}) {
  const reads = [];
  const scans = [];
  const changes = [];
  return {
    reads, scans, changes,
    GetScanDir: async () => folder,
    FindZoteroLibrary: async () => connection,
    ChooseDir: async () => '/new-papers',
    ChooseZoteroDir: async () => '/custom-Zotero',
    ConnectZotero: async path => {
      changes.push(path);
      return path;
    },
    UseFolderLibrary: async () => { changes.push('folder'); },
    ScanBooks: async dir => {
      scans.push(dir);
      return [{ path: `${dir}/paper.pdf` }];
    },
    ReadZoteroLibrary: async dir => {
      reads.push(dir);
      return { collections: [{ id: 1, name: 'Papers' }], pdfs: [] };
    },
  };
}

test('first run offers a discovered library and reads it only after confirmation', async t => {
  const service = mockService({ folder: '', connection: { path: '/Zotero' } });
  const library = mountLibrary(t, service);
  await flush();
  assert.equal(library.zoteroCandidate.value, '/Zotero');
  assert.equal(library.zoteroDir.value, '');
  assert.deepEqual(service.reads, []);
  assert.deepEqual(service.scans, []);

  assert.equal(await library.connectZotero(), true);
  await flush();
  assert.equal(library.zoteroDir.value, '/Zotero');
  assert.deepEqual(service.changes, ['/Zotero']);
  assert.deepEqual(service.reads, ['/Zotero']);
});

test('selecting a custom directory and connecting preserves the ordinary library', async t => {
  const service = mockService();
  const library = mountLibrary(t, service);
  await flush();

  await library.chooseZoteroDir();
  assert.equal(library.zoteroCandidate.value, '/custom-Zotero');
  assert.deepEqual(service.changes, []);
  assert.deepEqual(service.reads, []);
  await library.connectZotero();
  await library.useFolderLibrary();

  assert.equal(library.zoteroCandidate.value, '/custom-Zotero');
  assert.equal(library.zoteroDir.value, '');
  assert.equal(library.scanDir.value, '/papers');
  assert.deepEqual(service.changes, ['/custom-Zotero', 'folder']);
  assert.deepEqual(service.scans, ['/papers', '/papers']);
});

test('startup restores the confirmed source and a missing path stays in folder mode', async t => {
  const restored = mockService({ connection: { path: '/custom-Zotero', active: true } });
  const missing = mockService({ connection: { path: '/Zotero', missingPath: '/custom-Zotero' } });
  const resumedLibrary = mountLibrary(t, restored);
  const folderLibrary = mountLibrary(t, missing);
  await flush();

  assert.equal(resumedLibrary.zoteroDir.value, '/custom-Zotero');
  assert.deepEqual(restored.reads, ['/custom-Zotero']);
  assert.deepEqual(restored.scans, []);
  assert.equal(folderLibrary.zoteroDir.value, '');
  assert.equal(folderLibrary.missingZoteroDir.value, '/custom-Zotero');
  assert.deepEqual(missing.reads, []);
  assert.deepEqual(missing.scans, ['/papers']);
});

test('cancelled selection and failed connection keep the current source', async t => {
  const service = mockService({ connection: { path: '/Zotero' } });
  service.ChooseZoteroDir = async () => '';
  service.ConnectZotero = async () => { throw new Error('Directory was moved'); };
  const library = mountLibrary(t, service);
  await flush();

  await library.chooseZoteroDir();
  assert.equal(library.zoteroCandidate.value, '/Zotero');
  assert.equal(await library.connectZotero(), false);
  assert.equal(library.sourceError.value, 'Directory was moved');
  assert.equal(library.scanDir.value, '/papers');
  assert.deepEqual(service.reads, []);
});

test('switching to folders discards the in-flight Zotero result', async t => {
  const service = mockService({ connection: { path: '/Zotero' } });
  let finishRead;
  service.ReadZoteroLibrary = () => new Promise(resolve => { finishRead = resolve; });
  const library = mountLibrary(t, service);
  await flush();

  await library.connectZotero();
  assert.equal(library.zoteroLoading.value, true);
  await library.useFolderLibrary();
  finishRead({ collections: [{ name: 'Stale' }] });
  await flush();

  assert.equal(library.zoteroDir.value, '');
  assert.equal(library.zoteroLibrary.value, null);
  assert.equal(library.zoteroLoading.value, false);
  assert.equal(library.books.value[0].path, '/papers/paper.pdf');
});
