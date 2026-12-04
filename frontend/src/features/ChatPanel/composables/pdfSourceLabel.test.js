import test from 'node:test';
import assert from 'node:assert/strict';
import { pdfSourceLabel } from './pdfSourceLabel.js';

test('search labels take precedence over half-page location', () => {
  for (const part of ['full', 'left', 'right', 'top', 'bottom']) {
    assert.equal(pdfSourceLabel({ page: 3, part, sourceType: 'search' }), '第 3 页·搜索命中');
  }
});

test('read labels show every page range and handle older unspecified sources', () => {
  for (const [part, label] of Object.entries({ full: '整页', left: '左半页', right: '右半页', top: '上半页', bottom: '下半页' })) {
    assert.equal(pdfSourceLabel({ page: 4, part }), `第 4 页·${label}`);
  }
  assert.equal(pdfSourceLabel({ page: 4 }), '第 4 页');
});
