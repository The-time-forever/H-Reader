import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { pathToFileURL } from 'node:url';
import { createRenderer, h, nextTick, ref } from 'vue';
import { parse, compileScript } from '@vue/compiler-sfc';

const require = createRequire(import.meta.url);
function compile(name) {
  const { descriptor } = parse(readFileSync(new URL(name, import.meta.url), 'utf8'));
  return compileScript(descriptor, { id: 'selection-list-test', inlineTemplate: true }).content
    .replace(/from (['"])vue\1/g, `from '${pathToFileURL(require.resolve('vue/dist/vue.runtime.esm-bundler.js')).href}'`);
}
const cardURL = `data:text/javascript;base64,${Buffer.from(compile('./PdfSelectionCard.vue')).toString('base64')}`;
const listSource = compile('./PdfSelectionList.vue').replace("'./PdfSelectionCard.vue'", `'${cardURL}'`);
const { default: PdfSelectionList } = await import(`data:text/javascript;base64,${Buffer.from(listSource).toString('base64')}`);

function mount(compact) {
  const create = (type, text = '') => ({ type, text, props: {}, children: [] });
  const renderer = createRenderer({
    createElement: create, createText: text => create('#text', text), createComment: text => create('#comment', text),
    insert(node, parent, anchor) {
      if (node.parent) node.parent.children.splice(node.parent.children.indexOf(node), 1);
      const index = anchor ? parent.children.indexOf(anchor) : parent.children.length;
      parent.children.splice(index, 0, node);
      node.parent = parent;
    },
    remove(node) { node.parent.children.splice(node.parent.children.indexOf(node), 1); node.parent = null; },
    setText(node, text) { node.text = text; }, setElementText(node, text) { node.text = text; node.children = []; },
    parentNode: node => node.parent,
    nextSibling: node => node.parent?.children[node.parent.children.indexOf(node) + 1] || null,
    patchProp(node, key, _, value) { node.props[key] = value; },
  });
  const anchors = ref([
    { quote: 'first quote', regions: [{page:1}] },
    { quote: 'second quote', regions: [{page:3}] },
    { quote: 'third quote', regions: [{page:4}] },
  ]);
  const app = renderer.createApp({ render: () => h(PdfSelectionList, {
    anchors: anchors.value, compact, removable: compact,
    onRemove: index => { anchors.value = anchors.value.filter((_, i) => i !== index); },
  }) });
  const root = create('root');
  app.mount(root);
  function all(predicate, node = root) {
    return [...(predicate(node) ? [node] : []), ...node.children.flatMap(child => all(predicate, child))];
  }
  return { app, anchors, all };
}

test('draft list previews every quote and removes only the selected card', async () => {
  const view = mount(true);
  try {
    const previews = view.all(node => node.props.class === 'selection-preview');
    assert.equal(previews.length, 3);
    assert.equal(previews[1].props.title, '第 3 页\nsecond quote');
    previews[1].props.onClick();
    await nextTick();
    assert.equal(view.all(node => node.type === 'blockquote')[0].text, 'second quote');
    view.all(node => node.props['aria-label'] === '移除 PDF 选区')[1].props.onClick();
    await nextTick();
    assert.deepEqual(view.anchors.value.map(anchor => anchor.quote), ['first quote', 'third quote']);
    assert.equal(view.all(node => node.props.class === 'selection-preview').length, 2);
  } finally { view.app.unmount(); }
});

test('saved messages display every quoted passage and hide removal controls', () => {
  const view = mount(false);
  try {
    assert.deepEqual(view.all(node => node.type === 'blockquote').map(node => node.text),
      ['first quote', 'second quote', 'third quote']);
    assert.equal(view.all(node => node.props['aria-label'] === '移除 PDF 选区').length, 0);
  } finally { view.app.unmount(); }
});
