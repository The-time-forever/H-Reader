import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { pathToFileURL } from 'node:url';
import { createRenderer, h, nextTick } from 'vue';
import { parse, compileScript } from '@vue/compiler-sfc';
import { setToastInstance } from '../../../composables/useToast.js';

const require = createRequire(import.meta.url);
async function component(path) {
  const { descriptor } = parse(readFileSync(new URL(path, import.meta.url), 'utf8'));
  const source = compileScript(descriptor, { id: 'deletion-test', inlineTemplate: true }).content
    .replace(/from (['"])vue\1/g, `from '${pathToFileURL(require.resolve('vue/dist/vue.runtime.esm-bundler.js')).href}'`)
    .replace("'../composables/useSessionTitleEditing.js'", `'${new URL('../composables/useSessionTitleEditing.js', import.meta.url).href}'`)
    .replace("'../../../composables/useToast'", `'${new URL('../../../composables/useToast.js', import.meta.url).href}'`);
  return (await import(`data:text/javascript;base64,${Buffer.from(source).toString('base64')}`)).default;
}
const AnnotationPin = await component('../../Reader/components/AnnotationPin.vue');
const SessionList = await component('./SessionList.vue');

function mount(Component, props) {
  const oldWindow = globalThis.window;
  const oldDocument = globalThis.document;
  globalThis.window = { addEventListener() {}, removeEventListener() {} };
  globalThis.document = { addEventListener() {}, removeEventListener() {} };
  const create = (type, text = '') => ({ type, text, props: {}, children: [] });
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
  const root = create('root');
  const app = renderer.createApp({ render: () => h(Component, props) });
  app.mount(root);
  function find(predicate, node = root) {
    if (predicate(node)) return node;
    return node.children.map(child => find(predicate, child)).find(Boolean);
  }
  return { find, close() { app.unmount(); globalThis.window = oldWindow; globalThis.document = oldDocument; } };
}

test('right-clicking a pin requests the nearby menu without deleting it', () => {
  let context;
  let prevented = 0;
  let stopped = 0;
  const annotation = { id: 'pin-one', x: 0.25, y: 0.5 };
  const view = mount(AnnotationPin, { annotation, onContextmenu: (...args) => { context = args; } });
  try {
    const event = { clientX: 220, clientY: 340, preventDefault() { prevented++; }, stopPropagation() { stopped++; } };
    view.find(node => node.props.onContextmenu).props.onContextmenu(event);
    assert.equal(prevented, 1);
    assert.equal(stopped, 1);
    assert.equal(context[0], event);
    assert.equal(context[1].id, annotation.id);
  } finally { view.close(); }
});

test('pin menu deletes only after its action runs and retains failures for retry', async () => {
  const source = readFileSync(new URL('../../Reader/Reader.vue', import.meta.url), 'utf8');
  const handler = source.match(/^function handlePinContextMenu\(event, annotation\) \{[\s\S]*?^\}/m)[0];
  const menu = { value: null };
  const removed = [];
  let fail = false;
  const openNoteMenu = (event, actions) => { menu.value = { event, actions }; };
  const removeAnnotation = async id => { if (fail) throw new Error('delete failed'); removed.push(id); };
  const handle = new Function('openNoteMenu', 'removeAnnotation', 'noteMenu', `return (${handler});`)(openNoteMenu, removeAnnotation, menu);
  const event = { clientX: 220, clientY: 340 };
  const closeSource = source.match(/^function closeNoteMenu\(event\) \{[\s\S]*?^\}/m)[0];
  const close = new Function('noteMenu', `return (${closeSource});`)(menu);
  handle(event, { id: 'cancelled-pin' });
  close({target:{closest: () => null}});
  assert.equal(menu.value, null);
  assert.deepEqual(removed, []);
  handle(event, { id: 'pin-one' });
  assert.equal(menu.value.event, event);
  assert.equal(menu.value.actions[0].label, '删除大头针');
  assert.deepEqual(removed, []);
  await menu.value.actions[0].run();
  assert.deepEqual(removed, ['pin-one']);
  assert.equal(menu.value, null);
  handle(event, { id: 'pin-two' });
  fail = true;
  await assert.rejects(menu.value.actions[0].run(), /delete failed/);
  assert.notEqual(menu.value, null);
  assert.deepEqual(removed, ['pin-one']);
  const shell = readFileSync(new URL('../../Reader/components/PdfPageShell.vue', import.meta.url), 'utf8');
  assert.match(shell, /@contextmenu="\(event, annotation\) => emit\('pin-contextmenu', event, annotation\)"/);
  assert.match(source, /@pin-contextmenu="handlePinContextMenu"/);
});

for (const confirmed of [false, true]) {
  test(`session deletion near pointer, confirmation ${confirmed}`, async () => {
    let options;
    let settle;
    const deleted = [];
    const trigger = {};
    setToastInstance({ show: value => { options = value; return new Promise(resolve => { settle = resolve; }); } });
    const view = mount(SessionList, { sessions: [{session_id:'one', title:'Test session', message_count:2}],
      onDeleteSession: id => deleted.push(id) });
    try {
      view.find(node => node.props.class === 'chat-session-menu-btn').props.onClick({ stopPropagation() {} });
      await nextTick();
      const button = view.find(node => node.props.class === 'chat-menu-item chat-menu-item-danger');
      const pending = button.props.onClick({ detail:1, clientX:700, clientY:240,
        currentTarget:{ closest: () => ({querySelector: () => trigger}) } });
      assert.equal(options.anchor.trigger, trigger);
      assert.deepEqual(options.anchor.pointer, {x:700,y:240});
      assert.equal(options.danger, true);
      assert.match(options.message, /Test session/);
      assert.deepEqual(deleted, []);
      await nextTick();
      assert.equal(view.find(node => node.props.class === 'chat-session-menu'), undefined);
      settle(confirmed);
      await pending;
      assert.deepEqual(deleted, confirmed ? ['one'] : []);
    } finally { setToastInstance(null); view.close(); }
  });
}

test('keyboard session deletion anchors to the menu button', async () => {
  let options;
  const trigger = {};
  setToastInstance({ show: async value => { options = value; return false; } });
  const view = mount(SessionList, { sessions: [{session_id:'one', title:'Session'}] });
  try {
    view.find(node => node.props.class === 'chat-session-menu-btn').props.onClick({stopPropagation() {}});
    await nextTick();
    await view.find(node => node.props.class === 'chat-menu-item chat-menu-item-danger').props.onClick({detail:0, clientX:0, clientY:0,
      currentTarget:{closest: () => ({querySelector: () => trigger})}});
    assert.equal(options.anchor.trigger, trigger);
    assert.equal(options.anchor.pointer, null);
  } finally { setToastInstance(null); view.close(); }
});


test('anchored confirmation stays inside the window and falls back to its trigger for keyboard use', () => {
  const source = readFileSync(new URL('../../../components/ToastConfirm.vue', import.meta.url), 'utf8');
  const body = source.match(/^function positionPanel\(\) \{[\s\S]*?^\}/m)[0];
  const trigger = {getBoundingClientRect: () => ({right:300,bottom:200,top:180})};
  const options = {value:{anchor:{trigger,pointer:{x:799,y:590}}}};
  const panel = {value:{getBoundingClientRect: () => ({width:260,height:120})}};
  const position = {value:{}};
  const document = {documentElement:{clientWidth:800,clientHeight:600}};
  const place = new Function('options','panel','position','document', `return (${body});`)(options,panel,position,document);
  place();
  assert.deepEqual(position.value, {left:'532px',top:'462px'});
  options.value.anchor.pointer = {x:2,y:2};
  place();
  assert.deepEqual(position.value, {left:'8px',top:'10px'});
  options.value.anchor.pointer = null;
  place();
  assert.deepEqual(position.value, {left:'40px',top:'208px'});
});
