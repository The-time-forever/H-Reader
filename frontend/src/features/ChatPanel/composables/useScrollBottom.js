import { ref, nextTick } from 'vue';

const BOTTOM_TOLERANCE = 2;

export function useScrollBottom() {
  const userScrolledAway = ref(false);
  let lastScrollTop;

  const maxScrollTop = (container) => Math.max(0, container.scrollHeight - container.clientHeight);
  const captureScrollPosition = (container) => Math.max(0, container?.scrollTop || 0);

  // Clamp the previous position when content shrinks, so the browser's
  // adjustment to the new maximum doesn't count as a manual upward scroll.
  const recordScrollPosition = (container) => {
    const maximum = maxScrollTop(container);
    const position = Math.min(maximum, captureScrollPosition(container));
    const previous = lastScrollTop == null ? position : Math.min(maximum, lastScrollTop);
    lastScrollTop = position;
    if (position < previous) {
      userScrolledAway.value = true;
    } else if (position > previous && maximum - position <= BOTTOM_TOLERANCE) {
      userScrolledAway.value = false;
    }
  };

  const handleScroll = (event) => recordScrollPosition(event.currentTarget || event.target);

  const handleWheel = (event) => {
    // Wheel input arrives before the scroll event. Pause before a queued
    // update can move the viewport, even for a subpixel trackpad gesture.
    const container = event.currentTarget;
    if (event.deltaY < 0 && !event.ctrlKey && captureScrollPosition(container) > 0) {
      userScrolledAway.value = true;
    }
  };

  const setScrollPosition = (container, position) => {
    container.scrollTop = position;
    lastScrollTop = captureScrollPosition(container);
  };

  const restoreScrollPosition = async (container, position) => {
    if (!container) return;
    await nextTick();
    setScrollPosition(container, Math.min(maxScrollTop(container), position));
  };

  const scrollToBottom = async (container) => {
    if (!container || userScrolledAway.value) return;
    // Check again on every scheduled write, including a scroll whose event
    // hasn't arrived yet.
    const follow = () => {
      if (userScrolledAway.value) return false;
      recordScrollPosition(container);
      if (userScrolledAway.value) return false;
      setScrollPosition(container, container.scrollHeight);
      return true;
    };

    await nextTick();
    if (!follow()) return;
    requestAnimationFrame(() => {
      if (follow()) requestAnimationFrame(follow);
    });
  };

  const resetScrollState = () => {
    lastScrollTop = undefined;
    userScrolledAway.value = false;
  };

  const forceScrollToBottom = (container) => {
    resetScrollState();
    return scrollToBottom(container);
  };

  return {
    userScrolledAway,
    handleScroll,
    handleWheel,
    captureScrollPosition,
    restoreScrollPosition,
    scrollToBottom,
    forceScrollToBottom,
    resetScrollState,
  };
}
