import assert from 'node:assert/strict';
import test from 'node:test';

test('a notice limited to three displays resumes its count after a restart', async t => {
  const originalStorage = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  const saved = new Map([['hreader.notice.existing', '1']]);
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: { getItem: key => saved.get(key) ?? null, setItem: (key, value) => saved.set(key, value) },
  });
  t.after(() => {
    if (originalStorage) Object.defineProperty(globalThis, 'localStorage', originalStorage);
    else delete globalThis.localStorage;
  });
  const first = await import('./useNotice.js?before-restart');
  const restarted = await import('./useNotice.js?after-restart');
  const options = { key: 'pdf-marker-avoidance', limit: 3, duration: 0 };

  first.showNotice('first', options);
  assert.equal(first.notice.value.message, 'first');
  first.showNotice('second', options);
  assert.equal(first.notice.value.message, 'second');
  restarted.showNotice('third', options);
  assert.equal(restarted.notice.value.message, 'third');
  restarted.showNotice('fourth', options);
  assert.equal(restarted.notice.value.message, 'third');
  assert.equal(saved.get('hreader.notice.pdf-marker-avoidance'), '3');

  restarted.showNotice('already seen', { once: 'existing', duration: 0 });
  assert.equal(restarted.notice.value.message, 'third');
});
