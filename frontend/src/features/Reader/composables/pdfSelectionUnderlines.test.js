import test from 'node:test';
import assert from 'node:assert/strict';
import { groupSelectionUnderlines, readSelectionRegions } from './pdfSelectionUnderlines.js';

test('text selection is split by page and remains stable as page dimensions change', () => {
  const capture = scale => {
    const box = (left, top, right, bottom) => ({
      left: left * scale, top: top * scale, right: right * scale, bottom: bottom * scale,
      width: (right - left) * scale, height: (bottom - top) * scale,
    });
    const selection = {
      rangeCount: 1,
      getRangeAt: () => ({
        getClientRects: () => [box(20, 80, 90, 85), box(20, 90, 60, 95), box(25, 120, 70, 125)],
      }),
    };
    return readSelectionRegions(selection, {
      1: { getBoundingClientRect: () => box(10, 0, 110, 100) },
      2: { getBoundingClientRect: () => box(10, 110, 110, 210) },
    });
  };
  assert.deepEqual(capture(1), [
    { page: 1, rects: [[10, 80, 80, 85], [10, 90, 50, 95]] },
    { page: 2, rects: [[15, 10, 60, 15]] },
  ]);
  assert.deepEqual(capture(2), capture(1));
});

test('each marker controls only its own geometry, and point-only markers produce no line', () => {
  const regions = [{ page: 2, rects: [[10, 20, 40, 24]] }];
  const pin = { id: 'pin', selectionRegions: regions };
  const note = { id: 'note', selectionRegions: regions };
  const inline = { id: 'inline', selection: { regions: [{ ...regions[0], coordinateSpace: 'percent' }] } };
  const point = { id: 'old', selection: { regions: [{ page: 2, coordinateSpace: 'percent', rects: [[3, 4, 3, 4]] }] } };
  const group = () => groupSelectionUnderlines({ inline: [inline, point], note: [note], pin: [pin] });
  assert.deepEqual(group().get(2).map(line => line.kind), ['inline', 'note', 'pin']);
  inline.underlineHidden = true;
  pin.underlineHidden = true;
  assert.deepEqual(group().get(2).map(line => line.kind), ['note']);
  pin.underlineHidden = false;
  assert.deepEqual(group().get(2).map(line => line.kind), ['note', 'pin']);
});

test('inline selection draws one line when PDF.js reports both a span and its text bounds', () => {
  const pin = {
    id: 'inline',
    selection: { regions: [{ page: 1, coordinateSpace: 'percent', rects: [
      [10, 20.1, 40.0001, 23.9],
      [10, 20, 40, 24],
      [10, 20, 40, 24],
      [10, 26, 20, 30],
    ] }] },
  };
  assert.deepEqual(groupSelectionUnderlines({ inline: [pin] }).get(1).map(line => line.rect), [
    [10, 20, 40, 24],
    [10, 26, 20, 30],
  ]);
});
