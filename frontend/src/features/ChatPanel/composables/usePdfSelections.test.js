import test from 'node:test';
import assert from 'node:assert/strict';
import { usePdfSelections } from './usePdfSelections.js';

test('inserting selections appends each quote and removing one preserves the others', () => {
  const selections = usePdfSelections();
  const first = { documentId: 'pdf', quote: 'first', regions: [{ page: 1 }] };
  const second = { documentId: 'pdf', quote: 'second', regions: [{ page: 3 }] };
  selections.add(first);
  const previous = selections.anchors.value;
  selections.add(second);
  assert.deepEqual(selections.anchors.value, [first, second]);
  assert.notEqual(selections.anchors.value, previous);
  selections.remove(0);
  assert.deepEqual(selections.anchors.value, [second]);
  selections.clear();
  assert.deepEqual(selections.anchors.value, []);
});

test('identical insertions remain independently removable', () => {
  const selections = usePdfSelections();
  const anchor = { quote: 'same text', regions: [{ page: 1 }] };
  selections.add(anchor);
  selections.add(anchor);
  selections.remove(1);
  assert.deepEqual(selections.anchors.value, [anchor]);
});
