import { pdfMarkerShortcutLabel } from '../../../composables/keyboardPlatform.js';
import { showNotice } from '../../../composables/useNotice.js';

export function noticePdfMarkerShortcut() {
  showNotice(`按住 ${pdfMarkerShortcutLabel()} 可临时让标记淡出，方便选文`, {
    key: 'pdf-marker-avoidance',
    limit: 3,
  });
}
