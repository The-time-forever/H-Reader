export function isMacPlatform(platform = globalThis.navigator) {
  return /^mac/i.test(platform?.userAgentData?.platform || platform?.platform || '');
}

export function sidebarShortcutLabel(mode, platform) {
  const modifier = isMacPlatform(platform) ? '⌘' : 'Ctrl';
  const modifiedEnter = `${modifier} + Enter`;
  return mode === 'enter'
    ? `Enter 发送 · ${modifiedEnter} 换行`
    : `${modifiedEnter} 发送 · Enter 换行`;
}

export function pdfMarkerShortcutLabel(platform) {
  return isMacPlatform(platform) ? 'Option' : 'Alt';
}
