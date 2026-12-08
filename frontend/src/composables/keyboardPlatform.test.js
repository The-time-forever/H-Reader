import assert from 'node:assert/strict';
import test from 'node:test';
import { pdfMarkerShortcutLabel, sidebarShortcutLabel } from './keyboardPlatform.js';

for (const [name, platform, marker, enter] of [
  ['macOS WebKit', { platform: 'MacIntel' }, 'Option', '⌘ + Enter'],
  ['Windows WebView', { userAgentData: { platform: 'Windows' }, platform: 'Win32' }, 'Alt', 'Ctrl + Enter'],
  ['Linux WebKit', { platform: 'Linux x86_64' }, 'Alt', 'Ctrl + Enter'],
]) {
  test(`shows only the current platform keys on ${name}`, () => {
    assert.equal(pdfMarkerShortcutLabel(platform), marker);
    assert.equal(sidebarShortcutLabel('enter', platform), `Enter 发送 · ${enter} 换行`);
    assert.equal(sidebarShortcutLabel('modifier', platform), `${enter} 发送 · Enter 换行`);
  });
}
