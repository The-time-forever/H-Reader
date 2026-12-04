import { Clipboard } from '@wailsio/runtime';
import { showNotice } from '../../../composables/useNotice';
import './chatCopy.css';

export async function copyText(text) {
  try {
    await Clipboard.SetText(text);
    showNotice('已复制', { duration: 1600 });
  } catch (error) {
    console.error('复制到剪贴板失败:', error);
    showNotice('复制失败');
  }
}

export function copyCodeBlock(event) {
  const button = event.target.closest('.code-copy-btn');
  const code = button?.nextElementSibling?.querySelector('code');
  if (code) {
    copyText(code.textContent);
  }
}
