import { isMacPlatform } from '../../../composables/keyboardPlatform.js';

export function schedulePdfRenderFrame(callback, view = window) {
  const request = { view };
  const run = () => {
    if (request.cancelled) return;
    cancelPdfRenderFrame(request);
    callback();
  };
  request.frame = view.requestAnimationFrame(run);

  // WKWebView can report a focused AppKit window as hidden and suspend animation frames.
  if (isMacPlatform(view.navigator)) {
    request.timer = view.setTimeout(() => {
      if (view.document.hasFocus()) run();
    }, 100);
  }
  return request;
}

export function cancelPdfRenderFrame(request) {
  if (!request || request.cancelled) return;
  request.cancelled = true;
  request.view.cancelAnimationFrame(request.frame);
  if (request.timer !== undefined) request.view.clearTimeout(request.timer);
}
