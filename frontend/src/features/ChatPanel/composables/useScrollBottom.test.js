import assert from 'node:assert/strict';
import test from 'node:test';
import { useScrollBottom } from './useScrollBottom.js';

function setup(t) {
  const frames = [];
  const originalFrame = globalThis.requestAnimationFrame;
  globalThis.requestAnimationFrame = callback => frames.push(callback);
  t.after(() => { globalThis.requestAnimationFrame = originalFrame; });
  const viewport = {
    clientHeight: 200,
    scrollHeight: 500,
    get scrollTop() { return this.position; },
    set scrollTop(value) { this.position = Math.min(value, this.scrollHeight - this.clientHeight); },
    position: 0,
  };
  const follow = useScrollBottom();
  const scroll = (position) => {
    viewport.scrollTop = position;
    follow.handleScroll({ currentTarget: viewport });
  };
  const flushFrames = () => {
    while (frames.length) frames.shift()();
  };
  return { viewport, follow, scroll, flushFrames };
}

test('a one-pixel upward scroll pauses queued writes and later stream chunks', async (t) => {
  const { viewport, follow, scroll, flushFrames } = setup(t);
  await follow.scrollToBottom(viewport);
  assert.equal(viewport.scrollTop, 300);

  scroll(299);
  assert.equal(follow.userScrolledAway.value, true);
  flushFrames();
  assert.equal(viewport.scrollTop, 299);

  viewport.scrollHeight += 100;
  await follow.scrollToBottom(viewport);
  flushFrames();
  assert.equal(viewport.scrollTop, 299);
});

test('upward wheel input cancels an update before the scroll event arrives', async (t) => {
  const { viewport, follow, flushFrames } = setup(t);
  await follow.scrollToBottom(viewport);

  viewport.scrollHeight += 100;
  const update = follow.scrollToBottom(viewport);
  follow.handleWheel({ currentTarget: viewport, deltaY: -1 });
  await update;
  flushFrames();

  assert.equal(follow.userScrolledAway.value, true);
  assert.equal(viewport.scrollTop, 300);
});

test('following resumes once a downward scroll gets within two pixels of the bottom', async (t) => {
  const { viewport, follow, scroll, flushFrames } = setup(t);
  await follow.scrollToBottom(viewport);
  flushFrames();

  scroll(290);
  scroll(297);
  assert.equal(follow.userScrolledAway.value, true);
  scroll(298);
  assert.equal(follow.userScrolledAway.value, false);

  viewport.scrollHeight += 100;
  await follow.scrollToBottom(viewport);
  flushFrames();
  assert.equal(viewport.scrollTop, 400);
});

test('a queued write preserves an upward scrollbar move before its scroll event', async (t) => {
  const { viewport, follow, flushFrames } = setup(t);
  await follow.scrollToBottom(viewport);
  viewport.scrollTop -= 1;
  flushFrames();

  assert.equal(follow.userScrolledAway.value, true);
  assert.equal(viewport.scrollTop, 299);
});
