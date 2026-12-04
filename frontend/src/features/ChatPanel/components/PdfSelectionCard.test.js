import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { pathToFileURL } from 'node:url';
import { createRenderer, h, nextTick } from 'vue';
import { parse, compileScript } from '@vue/compiler-sfc';

const require = createRequire(import.meta.url);
const file = new URL('./PdfSelectionCard.vue', import.meta.url);
const { descriptor } = parse(readFileSync(file, 'utf8'));
const compiled = compileScript(descriptor, { id: 'selection-test', inlineTemplate: true }).content
  .replace(/from (['"])vue\1/g, `from '${pathToFileURL(require.resolve('vue/dist/vue.runtime.esm-bundler.js')).href}'`);
const { default: PdfSelectionCard } = await import(`data:text/javascript;base64,${Buffer.from(compiled).toString('base64')}`);

function mount(props) {
  const create = (type, text = '') => ({ type, text, props: {}, children: [] });
  const renderer = createRenderer({
    createElement: create, createText: text => create('#text', text), createComment: text => create('#comment', text),
    insert(node, parent) { parent.children.push(node); node.parent = parent; },
    remove(node) { node.parent.children.splice(node.parent.children.indexOf(node), 1); },
    setText(node, text) { node.text = text; }, setElementText(node, text) { node.text = text; node.children = []; },
    parentNode: node => node.parent, nextSibling: () => null,
    patchProp(node, key, _, value) { node.props[key] = value; },
  });
  const root = create('root');
  const app = renderer.createApp({ render: () => h(PdfSelectionCard, props) });
  app.mount(root);
  const find = (predicate, node = root) => predicate(node) ? node : node.children.map(child => find(predicate, child)).find(Boolean);
  return { app, root, find };
}

const anchor = { quote: 'Selected original text\nwith a second line.', regions: [{ page: 2 }, { page: 3 }, { page: 3 }] };

test('saved messages display the original quote and all distinct pages', () => {
  const view = mount({ anchor });
  assert.equal(view.find(node => node.type === 'blockquote').text, anchor.quote);
  assert.equal(view.find(node => node.props.class === 'selection-page').text, '第 2、3 页 · 引用原文');
  view.app.unmount();
});

test('draft selection has hover text, expands on click and removes separately', async () => {
  let removed = false;
  const view = mount({ anchor, compact: true, removable: true, onRemove: () => { removed = true; } });
  const preview = view.find(node => node.props.class === 'selection-preview');
  assert.equal(preview.props.title, `第 2、3 页\n${anchor.quote}`);
  assert.equal(view.find(node => node.type === 'blockquote'), undefined);
  preview.props.onClick();
  await nextTick();
  assert.equal(view.find(node => node.type === 'blockquote').text, anchor.quote);
  assert.equal(preview.props['aria-expanded'], true);
  view.find(node => node.props['aria-label'] === '移除 PDF 选区').props.onClick();
  assert.equal(removed, true);
  view.app.unmount();
});

test('position-only selections remain readable', () => {
  const view = mount({ anchor: { regions: [{ page: 4 }] } });
  assert.equal(view.find(node => node.type === 'blockquote').text, '已选择 PDF 位置，没有选中文字。');
  view.app.unmount();
});
