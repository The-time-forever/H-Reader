import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const source = readFileSync(new URL('./useMessageActions.js', import.meta.url), 'utf8')
  .replace(/^import .*;\r?\n/gm, '').replace('export function useMessageActions', 'function useMessageActions');
const load = new Function('ChatService', `${source}\nreturn useMessageActions;`);

function setup(overrides = {}) {
  const calls = [];
  const bridge = {
    RollbackSessionMessages: async (...args) => { calls.push(['delete', ...args]); return 1; },
    PrepareSessionMessageEdit: async (...args) => { calls.push(['edit', ...args]); return 1; },
    ...overrides,
  };
  const state = {
    activeSessionId: { value: 'session' },
    messages: { value: [
      { role: 'user', content: 'earlier' }, { role: 'assistant', content: 'earlier answer' },
      { role: 'user', content: 'question' }, { role: 'assistant', content: 'answer' },
    ] },
    errorMessage: { value: '' },
    loadSession: async (...args) => calls.push(['load', ...args]),
    props: { scopeType: 'book', readerRef: { loadAnnotations: async () => calls.push(['pins']) } },
    scopeBookPath: { value: '/test.pdf' },
    draft: { value: '' },
  };
  return { ...state, calls, actions: load(bridge)(state) };
}

test('deleting a round uses backend synchronization and refreshes visible pins', async () => {
  const view = setup();
  await view.actions.handleDeleteRound(3);
  assert.deepEqual(view.calls, [
    ['delete', 'book', '/test.pdf', 'session', 1],
    ['load', 'session', { keepSelection: true }], ['pins'],
  ]);
});

test('editing uses the persisted edit operation and returns the original question', async () => {
  const view = setup();
  assert.equal(await view.actions.handleEditMessage(2), 'question');
  assert.deepEqual(view.calls, [
    ['edit', 'book', '/test.pdf', 'session'],
    ['load', 'session', { keepSelection: true }], ['pins'],
  ]);
});

test('failed edit leaves the draft and displayed pins alone', async () => {
  const view = setup({ PrepareSessionMessageEdit: async () => { throw new Error('disk failure'); } });
  assert.equal(await view.actions.handleEditMessage(2), null);
  assert.match(view.errorMessage.value, /disk failure/);
  assert.deepEqual(view.calls, []);
});

test('older rounds cannot accidentally delete or edit the latest round', async () => {
  const view = setup();
  await view.actions.handleDeleteRound(0);
  assert.equal(await view.actions.handleEditMessage(0), null);
  assert.deepEqual(view.calls, []);
});

test('switching books during rollback does not refresh the new reader or load the old session', async () => {
  let view;
  view = setup({ RollbackSessionMessages: async () => {
    view.scopeBookPath.value = '/other.pdf';
    view.activeSessionId.value = 'other';
    return 1;
  } });
  await view.actions.handleDeleteRound(3);
  assert.deepEqual(view.calls, []);
});

test('repeated clicks during rollback delete only one round', async () => {
  let finish;
  let calls = 0;
  const view = setup({ RollbackSessionMessages: async () => {
    calls++;
    await new Promise(resolve => { finish = resolve; });
    return 1;
  } });
  const first = view.actions.handleDeleteRound(3);
  await view.actions.handleDeleteRound(3);
  finish();
  await first;
  assert.equal(calls, 1);
});
