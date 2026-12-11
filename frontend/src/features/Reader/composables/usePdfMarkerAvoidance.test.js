import assert from 'node:assert/strict';
import test from 'node:test';
import { createRenderer } from 'vue';
import { usePdfMarkerAvoidance } from './usePdfMarkerAvoidance.js';

function setup(t) {
  const events = new EventTarget();
  const originalWindow = globalThis.window;
  globalThis.window = events;
  const renderer = createRenderer({ createComment: () => ({}), insert() {}, remove() {},
    parentNode: () => null, nextSibling: () => null });
  let state;
  const app = renderer.createApp({ setup() {
    state = usePdfMarkerAvoidance();
    return () => null;
  } });
  app.mount({});
  t.after(() => {
    app.unmount();
    if (originalWindow === undefined) delete globalThis.window;
    else globalThis.window = originalWindow;
  });
  return {
    ...state,
    dispatch(type, fields) {
      events.dispatchEvent(Object.assign(new Event(type), fields));
    },
  };
}

function pointerOn(selector, button = 0) {
  return {
    button, isPrimary: true, pointerId: 1,
    target: { closest: query => query === selector },
  };
}

test('Option lets the pointer through and releasing it mid-drag keeps markers out of the way', t => {
  const { markersAvoidPointer, onTextPointerDown, dispatch } = setup(t);
  dispatch('keydown', { key: 'Alt', altKey: true });
  assert.equal(markersAvoidPointer.value, true);
  onTextPointerDown(pointerOn('.textLayer'));
  dispatch('keyup', { key: 'Alt', altKey: false });
  assert.equal(markersAvoidPointer.value, true);
  dispatch('pointerup', { pointerId: 1 });
  assert.equal(markersAvoidPointer.value, false);
});

test('only primary text drags trigger avoidance, and cancel or blur restores hit targets', t => {
  const { markersAvoidPointer, onTextPointerDown, dispatch } = setup(t);
  onTextPointerDown(pointerOn('.pdf-page-marker'));
  onTextPointerDown(pointerOn('.textLayer', 2));
  assert.equal(markersAvoidPointer.value, false);
  onTextPointerDown(pointerOn('.textLayer'));
  assert.equal(markersAvoidPointer.value, true);
  dispatch('pointercancel', { pointerId: 1 });
  assert.equal(markersAvoidPointer.value, false);
  dispatch('keydown', { key: 'Alt', altKey: true });
  onTextPointerDown(pointerOn('.textLayer'));
  dispatch('blur');
  assert.equal(markersAvoidPointer.value, false);
});
