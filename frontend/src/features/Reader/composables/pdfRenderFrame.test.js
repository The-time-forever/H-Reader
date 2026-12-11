import assert from 'node:assert/strict';
import test from 'node:test';
import { cancelPdfRenderFrame, schedulePdfRenderFrame } from './pdfRenderFrame.js';

function clock(platform = 'MacIntel') {
  const frames = new Map();
  const timers = new Map();
  let nextId = 0;
  let focused = true;
  return {
    frames,
    timers,
    setFocus: value => { focused = value; },
    view: {
      navigator: { platform },
      document: { hasFocus: () => focused },
      requestAnimationFrame: callback => { frames.set(++nextId, callback); return nextId; },
      cancelAnimationFrame: id => frames.delete(id),
      setTimeout: callback => { timers.set(++nextId, callback); return nextId; },
      clearTimeout: id => timers.delete(id),
    },
  };
}

for (const source of ['frames', 'timers']) {
  test(`macOS PDF painting proceeds once when ${source} fire first`, () => {
    const scheduling = clock();
    let paints = 0;
    schedulePdfRenderFrame(() => paints++, scheduling.view);
    const [frame] = scheduling.frames.values();
    const [timer] = scheduling.timers.values();
    (source === 'frames' ? frame : timer)();
    (source === 'frames' ? timer : frame)();
    assert.equal(paints, 1);
    assert.equal(scheduling.frames.size + scheduling.timers.size, 0);
  });
}

test('cancelled PDF painting cannot resume from either callback', () => {
  const { view, frames, timers } = clock();
  const handle = schedulePdfRenderFrame(() => assert.fail('cancelled paint ran'), view);
  const [frame] = frames.values();
  const [timer] = timers.values();
  cancelPdfRenderFrame(handle);
  frame();
  timer();
  assert.equal(frames.size + timers.size, 0);
});

test('unfocused macOS windows and other platforms wait for a native frame', () => {
  const mac = clock();
  const windows = clock('Win32');
  let paints = 0;
  schedulePdfRenderFrame(() => paints++, mac.view);
  schedulePdfRenderFrame(() => paints++, windows.view);
  mac.setFocus(false);
  mac.timers.values().next().value();
  assert.equal(windows.timers.size, 0);
  assert.equal(paints, 0);
  mac.frames.values().next().value();
  windows.frames.values().next().value();
  assert.equal(paints, 2);
});
