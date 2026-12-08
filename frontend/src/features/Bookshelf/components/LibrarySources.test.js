import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { pathToFileURL } from 'node:url';
import { createRenderer, h, nextTick } from 'vue';
import { parse, compileScript } from '@vue/compiler-sfc';

const require = createRequire(import.meta.url);
const { descriptor } = parse(readFileSync(new URL('./LibrarySources.vue', import.meta.url), 'utf8'));
// Test interactions without browser-only CSS transition hooks.
descriptor.template.content = descriptor.template.content.replace(/<Transition[^>]*>/, '').replace('</Transition>', '');
const source = compileScript(descriptor, { id: 'library-sources-test', inlineTemplate: true }).content
  .replace(/from (['"])vue\1/g, `from '${pathToFileURL(require.resolve('vue/dist/vue.runtime.esm-bundler.js')).href}'`);
const Component = (await import(`data:text/javascript;base64,${Buffer.from(source).toString('base64')}`)).default;

function mount(t, props) {
  const oldDocument = globalThis.document;
  const listeners = {};
  globalThis.document = { activeElement: null, addEventListener(type, fn) { listeners[type] = fn; }, removeEventListener(type) { delete listeners[type]; } };
  const create = (type, text = '') => ({ type, text, props: {}, children: [], focus() { document.activeElement = this; } });
  const body = create('body');
  const renderer = createRenderer({
    createElement: create, createText: text => create('#text', text), createComment: text => create('#comment', text),
    querySelector: () => body,
    insert(node, parent, anchor) {
      if (node.parent) node.parent.children.splice(node.parent.children.indexOf(node), 1);
      const index = anchor ? parent.children.indexOf(anchor) : parent.children.length;
      parent.children.splice(index, 0, node); node.parent = parent;
    },
    remove(node) { node.parent.children.splice(node.parent.children.indexOf(node), 1); },
    setText(node, text) { node.text = text; }, setElementText(node, text) { node.text = text; node.children = []; },
    parentNode: node => node.parent, nextSibling: node => node.parent?.children[node.parent.children.indexOf(node) + 1] || null,
    patchProp(node, key, _, value) { node.props[key] = value; },
  });
  const app = renderer.createApp({ render: () => h(Component, props) });
  app.mount(create('root'));
  t.after(() => { app.unmount(); globalThis.document = oldDocument; });
  function find(predicate, node = body) { return predicate(node) ? node : node.children.map(child => find(predicate, child)).find(Boolean); }
  return { find, listeners };
}

test('Zotero discovery asks before opening and uses a labelled dialog', t => {
  let accepted = 0;
  const view = mount(t, { open: true, discoveredPath: '/QA/Zotero', onAccept: () => accepted++ });
  assert.equal(accepted, 0);
  assert.equal(view.find(n => n.props.role === 'dialog').props['aria-modal'], 'true');
  assert.ok(view.find(n => n.text === '/QA/Zotero'));
  view.find(n => n.type === 'button' && n.text === '打开 Zotero').props.onClick();
  assert.equal(accepted, 1);
});

test('removing a saved source requires its inline confirmation', async t => {
  const removed = [];
  const view = mount(t, { open: true, entries: [{ id: 'one', name: 'Papers', path: '/QA/Papers', kind: 'folder' }], onRemove: id => removed.push(id) });
  view.find(n => n.props['aria-label'] === '移除书库 Papers').props.onClick();
  await nextTick();
  assert.deepEqual(removed, []);
  assert.ok(view.find(n => n.text.includes('不会删除任何文件')));
  view.find(n => n.type === 'button' && n.text === '移除').props.onClick();
  assert.deepEqual(removed, ['one']);
});

test('Escape closes the source dialog but cannot interrupt a pending mutation', t => {
  let closed = 0;
  const view = mount(t, { open: true, busy: true, onClose: () => closed++ });
  view.listeners.keydown({ key: 'Escape', preventDefault() {}, stopPropagation() {} });
  assert.equal(closed, 0);
  assert.equal(view.find(n => n.props['aria-label'] === '关闭书库窗口').props.disabled, true);
});
