import { boundsOf, splitTextColumns } from './pdfPageStructure.js';

const citationPattern = /\[\s*\d+(?:\s*[,;–—-]\s*\d+)*\s*\]/g;
const formulaNumber = String.raw`(?:[A-Z]\.\s*)?\d+(?:\s*\.\s*\d+)*(?:\s*[a-z])?`;
const formulaPattern = new RegExp(String.raw`[(（]\s*(${formulaNumber})\s*[)）]`, 'g');
const appendixHeading = /^\s*(?:appendix(?:\s+([A-Z])(?=\s|[.:]|$))?|supplementary material|附录)(?=\s|[.:：]|$)/i;

function normalizeFormulaNumber(number) {
  return number.replace(/\s+/g, '');
}

export function parseSelectedFormulaNumber(text) {
  const match = new RegExp(String.raw`^(?:[(（]\s*(${formulaNumber})\s*[)）]|(${formulaNumber}))$`).exec(text.trim());
  return match ? normalizeFormulaNumber(match[1] ?? match[2]) : null;
}
const referencesHeading = /^(?:references(?: and notes)?|bibliography|works cited|参考文献)\s*[:：]?$/i;
const mathPattern = /[=≈≠≤≥∑∫√±×÷∂∞]|\s[+−-]\s/u;

function extractLines(items, pageNum, viewport) {
  const lines = [];
  let line;
  for (const [itemIndex, item] of items.entries()) {
    if (!item.str && !item.hasEOL) continue;
    const [x, y] = viewport.convertToViewportPoint(item.transform[4], item.transform[5]);
    const fontHeight = item.height || 10;
    // PDF.js may emit equation numbers and superscripts as separate items.
    if (!line || Math.abs(line.y - y) > Math.max(3, fontHeight * 0.55)) {
      line = { pageNum, x, y, fontHeight, text: '', parts: [], width: viewport.width, height: viewport.height };
      lines.push(line);
    }
    const start = line.text.length;
    line.text += item.str;
    if (item.str) line.parts.push({ itemIndex, start, end: line.text.length, x, y, fontHeight: item.height, width: item.width });
    if (item.hasEOL) line = null;
  }
  return lines;
}

function spansFor(line, start = 0, end = line.text.length) {
  return line.parts.filter(part => part.end > start && part.start < end).map(part => ({
    pageNum: line.pageNum,
    itemIndex: part.itemIndex,
    start: Math.max(start, part.start) - part.start,
    end: Math.min(end, part.end) - part.start,
  }));
}

function sourcePosition(line, index) {
  const part = line.parts.find(part => index >= part.start && index < part.end);
  return part ? part.x + part.width * (index - part.start) / (part.end - part.start) : line.x;
}

function assignColumns(lines) {
  const rows = lines.filter(line => line.text.trim()).map(line => ({
    line,
    rect: [
      Math.min(...line.parts.map(part => part.x)),
      line.y,
      Math.max(...line.parts.map(part => part.x + part.width)),
      line.y + line.fontHeight,
    ],
  }));
  for (const group of splitTextColumns(rows)) {
    if (group.uncertain || group.items.length === rows.length) continue;
    const [left, , right] = boundsOf(group.items.map(item => item.rect));
    const column = { left, right };
    for (const { line } of group.items) line.column = column;
  }
}

function gapBeforeNumber(line, index, equationLine) {
  const before = line.text.slice(0, index).trimEnd();
  if (before) {
    const lastCharacter = before.length - 1;
    const part = line.parts.find(item => item.start <= lastCharacter && lastCharacter < item.end);
    if (part) {
      const right = part.x + part.width * (before.length - part.start) / (part.end - part.start);
      return sourcePosition(line, index) - right;
    }
  }
  return sourcePosition(line, index) - Math.max(...equationLine.parts.map(part => part.x + part.width));
}

async function readTextItems(page) {
  const reader = page.streamTextContent({ disableNormalization: true, includeMarkedContent: true }).getReader();
  const items = [];
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) return items;
      for (const item of value.items) {
        if (typeof item.str === 'string') items.push(item);
      }
    }
  } finally {
    reader.releaseLock();
  }
}

async function readPage(pdf, pageNum) {
  const page = await pdf.getPage(pageNum);
  const viewport = page.getViewport({ scale: 1 });
  const [items, annotations] = await Promise.all([
    readTextItems(page),
    page.getAnnotations().catch(() => []),
  ]);
  const links = annotations.filter(item => item.subtype === 'Link' && item.dest && item.rect).map(item => {
    const [x1, y1, x2, y2] = viewport.convertToViewportRectangle(item.rect);
    return {
      dest: item.dest,
      left: Math.min(x1, x2), right: Math.max(x1, x2),
      top: Math.min(y1, y2), bottom: Math.max(y1, y2),
    };
  });
  const lines = extractLines(items, pageNum, viewport);
  assignColumns(lines);
  return { viewport, links, lines };
}

function findReferences(lines) {
  let heading = lines.length - 1;
  while (heading >= 0 && !referencesHeading.test(lines[heading].text.trim())) heading--;
  const references = new Map();
  const appendix = heading >= 0 ? lines.findIndex((line, index) => index > heading &&
    appendixHeading.test(line.text)) : -1;
  const body = heading >= 0 ? [...lines.slice(0, heading), ...lines.slice(appendix < 0 ? lines.length : appendix)] : lines;
  const bibliography = heading >= 0 ? lines.slice(heading + 1) : [];
  const entryPattern = bibliography.some(line => /^\s*\[\d+\]\s*\S/.test(line.text))
    ? /^\s*\[(\d+)\]\s*(?=\S)/
    : /^\s*(\d+)[.)]\s+(?=\S)/;
  let entry;
  for (const line of bibliography) {
    const match = line.text.match(entryPattern);
    if (match) {
      const number = match[1];
      entry = { number, kind: 'citation', pageNum: line.pageNum, y: line.y, yRatio: line.y / line.height, lines: [] };
      if (!references.has(number)) references.set(number, []);
      references.get(number).push(entry);
    } else if (appendixHeading.test(line.text)) {
      break;
    }
    if (entry && line.text.trim()) entry.lines.push(line);
  }
  for (const entries of references.values()) {
    for (const target of entries) {
      target.preview = target.lines.map(line => line.text.trim()).join(' ');
      target.spans = target.lines.flatMap(line => spansFor(line));
      delete target.lines;
    }
  }
  return { body, references };
}

function groupByPage(entries, pageOf) {
  const pages = new Map();
  for (const entry of entries) {
    const page = pageOf(entry);
    if (!pages.has(page)) pages.set(page, []);
    pages.get(page).push(entry);
  }
  return pages;
}

function formulaScopes(lines) {
  const scopes = new Map();
  let scope = 'main';
  for (const line of lines) {
    const heading = line.text.match(appendixHeading);
    if (heading && !formulaPatternForLine(line).length) {
      scope = heading[1]?.toUpperCase() ?? `appendix:${line.pageNum}:${line.y}`;
    }
    scopes.set(line, scope);
  }
  return scopes;
}

function formulaPatternForLine(line) {
  return [...line.text.matchAll(formulaPattern)];
}

function formulaTextEvidence(text) {
  // Prose can contain math inline, even when the prose is only a few words long.
  if (/\b(?:if|see|using|where|when|with|from|case|option|equations?|eqs?|then|for)\b|\b[a-z]{4,}\s+[a-z]{4,}\b/i.test(text)) return null;
  if (mathPattern.test(text)) return 'strong';
  if (/^[a-zα-ω]\s*(?:\([^()]+\)|[_^₀-₉¹²³]+[\wα-ω]*)/iu.test(text) ||
    /[∏∇∝≡⇒→⊗⊕]/u.test(text)) return 'weak';
  return null;
}

function lineRight(line) {
  return Math.max(...line.parts.map(part => part.x + part.width));
}

function isStackedFormulaNumber(line, match, pageLines) {
  const part = line.parts.find(part => part.start <= match.index && match.index < part.end);
  if (!part?.fontHeight || part.start !== match.index || part.end !== match.index + match[0].length) return false;
  const x = sourcePosition(line, match.index);
  return pageLines.some(other => other !== line && other.column === line.column &&
    other.parts.some(neighbor => neighbor.fontHeight > 0 &&
      Math.abs(part.y - neighbor.y) >= part.fontHeight * 0.45 &&
      Math.abs(part.y - neighbor.y) <= part.fontHeight * 1.5 &&
      neighbor.fontHeight <= part.fontHeight * 1.02 &&
      Math.abs(x - neighbor.x) <= 0.5));
}

function findFormulas(lines, scopes) {
  const candidates = new Map();
  const linesByPage = groupByPage(lines.filter(line => line.text.trim()), line => line.pageNum);
  const possible = [];
  for (const line of lines) {
    const match = formulaPatternForLine(line).at(-1);
    if (!match || line.text.slice(match.index + match[0].length).trim()) continue;
    const pageLines = linesByPage.get(line.pageNum);
    if (isStackedFormulaNumber(line, match, pageLines)) continue;
    const labelHeight = line.parts.find(part => part.start <= match.index && match.index < part.end)?.fontHeight ||
      line.fontHeight;
    const before = line.text.slice(0, match.index).trim();
    const offset = sourcePosition(line, match.index);
    const { left, right } = line.column ?? { left: 0, right: line.width };
    if (!(right > left)) continue;
    const position = (offset - left) / (right - left);
    const detachedNumber = /^[,.;，。；]*$/.test(before);
    let equationLine = line;
    if (detachedNumber) {
      // Content stream order can differ from the placement on the page.
      equationLine = linesByPage.get(line.pageNum).filter(other => other !== line &&
        other.column === line.column && Math.abs(other.y - line.y) <= Math.max(4, line.fontHeight * 0.8) &&
        lineRight(other) <= offset + 2 && !formulaPatternForLine(other).length &&
        formulaTextEvidence(other.text.trim())).sort((a, b) =>
        Math.abs(a.y - line.y) - Math.abs(b.y - line.y) || lineRight(b) - lineRight(a))[0];
    }
    if (!equationLine) continue;
    let evidence = formulaTextEvidence(detachedNumber ? equationLine.text.trim() : before);
    if (!evidence && position >= 0.65 && line.x > left + (right - left) * 0.15 &&
      /[,.;，。；]$/.test(before)) {
      // A superscript or subscript can split off the tail of a displayed equation.
      const fragments = linesByPage.get(line.pageNum).filter(other => other !== line &&
        other.column === line.column && Math.abs(other.y - line.y) <= labelHeight * 0.85 &&
        lineRight(other) <= line.x + line.fontHeight);
      const indented = fragments.every(other => other.x > left + line.fontHeight);
      if (indented && fragments.some(other => formulaTextEvidence(other.text.trim()) === 'strong')) {
        evidence = 'strong';
      }
    }
    if (!evidence) continue;

    const gap = gapBeforeNumber(line, match.index, equationLine);
    const separated = position >= 0.4 && gap >= Math.max(8, line.fontHeight * 1.25);
    const number = normalizeFormulaNumber(match[1]);
    possible.push({ line, match, number, offset, position, separated, evidence });
  }

  const possibleByPage = groupByPage(possible, candidate => candidate.line.pageNum);
  for (const { line, match, number, offset, position, separated, evidence } of possible) {
    const aligned = possibleByPage.get(line.pageNum).some(other => other.line !== line &&
      other.line.column === line.column && other.evidence === 'strong' &&
      Math.abs(other.line.y - line.y) > line.fontHeight && Math.abs(other.offset - offset) <= line.fontHeight);
    if (evidence === 'weak' ? !(position >= 0.65 || aligned) : !(position >= 0.55 || separated || aligned)) continue;
    const target = {
      number, kind: 'formula', pageNum: line.pageNum, y: line.y, yRatio: line.y / line.height,
      scope: scopes.get(line), fontHeight: line.fontHeight,
      preview: `公式 (${number}) · 第 ${line.pageNum} 页`,
      spans: spansFor(line, match.index, match.index + match[0].length),
    };
    if (!candidates.has(number)) candidates.set(number, []);
    candidates.get(number).push(target);
  }
  return candidates;
}

function candidateAtDestination(candidates, destination) {
  if (!destination) return candidates.length === 1 ? candidates[0] : null;
  const matches = candidates.filter(candidate => candidate.pageNum === destination.pageNum);
  if (matches.length <= 1) return matches[0] ?? null;
  if (destination.y === null) return null;
  return matches.reduce((best, target) =>
    Math.abs(target.y - destination.y) < Math.abs(best.y - destination.y) ? target : best);
}

function resolveFormula(candidates, destination, scope) {
  if (destination) {
    const onPage = candidates.filter(target => target.pageNum === destination.pageNum);
    if (destination.y === null) return onPage.length === 1 ? onPage[0] : null;
    const nearby = onPage.filter(target => Math.abs(target.y - destination.y) <= Math.max(12, target.fontHeight * 2));
    nearby.sort((a, b) => Math.abs(a.y - destination.y) - Math.abs(b.y - destination.y));
    if (nearby.length > 1 && Math.abs(Math.abs(nearby[0].y - destination.y) -
      Math.abs(nearby[1].y - destination.y)) < 3) return null;
    return nearby[0] ?? null;
  }
  if (candidates.length === 1) return candidates[0];
  const local = candidates.filter(target => target.scope === scope);
  return local.length === 1 ? local[0] : null;
}

async function destinationFor(pdf, pages, link, cache) {
  if (!link) return null;
  const key = JSON.stringify(link.dest);
  if (!cache.has(key)) {
    cache.set(key, (async () => {
      const dest = typeof link.dest === 'string' ? await pdf.getDestination(link.dest) : link.dest;
      if (!dest) return null;
      const pageNum = (typeof dest[0] === 'number' ? dest[0] : await pdf.getPageIndex(dest[0])) + 1;
      const [, mode, x, y] = dest;
      const pdfY = mode?.name === 'XYZ' ? y : mode?.name === 'FitH' || mode?.name === 'FitBH' ? x : null;
      const viewport = pages.get(pageNum)?.viewport;
      return { pageNum, y: viewport && Number.isFinite(pdfY) ? viewport.convertToViewportPoint(0, pdfY)[1] : null };
    })().catch(() => null));
  }
  return cache.get(key);
}

export async function buildPdfLinkIndex(pdf, isCurrent = () => true) {
  const pages = new Map();
  for (let pageNum = 1; pageNum <= pdf.numPages && isCurrent(); pageNum++) {
    try {
      pages.set(pageNum, await readPage(pdf, pageNum));
    } catch (error) {
      if (isCurrent()) console.warn('读取 PDF 链接失败', pageNum, error);
    }
  }
  const linksByPage = new Map();
  const { body, references } = findReferences([...pages.values()].flatMap(page => page.lines));
  const scopes = formulaScopes(body);
  const formulas = findFormulas(body, scopes);
  const bodyByPage = groupByPage(body, line => line.pageNum);
  const cache = new Map();

  async function addLink(line, number, start, end, candidates = [], nativeLink, isFormula = false) {
    if (!candidates.length || !isCurrent()) return;
    const spans = spansFor(line, start, end);
    const first = spans[0];
    if (!first) return;
    if (candidates.some(target => target.spans[0]?.pageNum === first.pageNum &&
      target.spans[0]?.itemIndex === first.itemIndex && target.spans[0]?.start === first.start)) return;
    const x = sourcePosition(line, (start + end) / 2);
    const annotation = nativeLink ?? pages.get(line.pageNum)?.links.find(link =>
      (typeof link.dest !== 'string' || !/^cite\.bib\d+$/.test(link.dest) ||
        (!isFormula && link.dest === `cite.bib${number}`)) &&
      x >= link.left - 2 && x <= link.right + 2 && line.y >= link.top - 3 && line.y <= link.bottom + 3);
    const destination = await destinationFor(pdf, pages, annotation, cache);
    const target = isFormula
      ? (annotation && !destination ? null : resolveFormula(candidates, destination, scopes.get(line)))
      : candidateAtDestination(candidates, destination);
    if (!target) return;
    const hitRect = destination && target.kind === 'citation' ? {
      x: annotation.left / line.width, y: annotation.top / line.height,
      width: (annotation.right - annotation.left) / line.width,
      height: (annotation.bottom - annotation.top) / line.height,
    } : null;
    if (!linksByPage.has(line.pageNum)) linksByPage.set(line.pageNum, []);
    linksByPage.get(line.pageNum).push({
      id: `${line.pageNum}:${first.itemIndex}:${first.start}`, number, spans, target, hitRect,
    });
  }

  for (const line of body) {
    if (!isCurrent()) break;
    const groups = [...line.text.matchAll(citationPattern)];
    const lineRight = Math.max(...line.parts.map(part => part.x + part.width));
    const annotations = pages.get(line.pageNum).links.filter(link =>
      link.left >= line.x - 2 && link.right <= lineRight + 2 &&
      line.y >= link.top - 3 && line.y <= link.bottom + 3).sort((a, b) => a.left - b.left);
    for (const [groupIndex, group] of groups.entries()) {
      const numbers = [...group[0].matchAll(/\d+/g)];
      for (const [index, number] of numbers.entries()) {
        const previous = numbers[index - 1];
        const start = group.index + (index === 0 ? 0 : number.index);
        const end = group.index + (index === numbers.length - 1 ? group[0].length : number.index + number[0].length);
        if (previous && /^\s*[-–—]\s*$/.test(group[0].slice(previous.index + previous[0].length, number.index))
          && Number(number[0]) - Number(previous[0]) === 2) {
          const middle = String(Number(previous[0]) + 1);
          await addLink(line, middle, group.index + previous.index + previous[0].length,
            group.index + number.index, references.get(middle));
        }
        const namedAnnotations = annotations.filter(link => link.dest === `cite.bib${number[0]}`);
        const matchingAnnotation = namedAnnotations.length === 1 &&
          groups.filter(match => [...match[0].matchAll(/\d+/g)].some(value => value[0] === number[0])).length === 1
          ? namedAnnotations[0] : null;
        const orderedAnnotation = numbers.length === 1 && annotations.length === groups.length &&
          groups.every(match => /^\[\s*\d+\s*\]$/.test(match[0])) ? annotations[groupIndex] : null;
        await addLink(line, number[0], start, end, references.get(number[0]),
          matchingAnnotation ?? (typeof orderedAnnotation?.dest === 'string' &&
            /^cite\.bib\d+$/.test(orderedAnnotation.dest) && orderedAnnotation.dest !== `cite.bib${number[0]}`
            ? null : orderedAnnotation));
      }
    }
    for (const match of formulaPatternForLine(line)) {
      if (isStackedFormulaNumber(line, match, bodyByPage.get(line.pageNum))) continue;
      const number = normalizeFormulaNumber(match[1]);
      await addLink(line, number, match.index, match.index + match[0].length, formulas.get(number), undefined, true);
    }
  }
  const formulaTargets = new Map([...formulas].filter(([, targets]) => targets.length === 1)
    .map(([number, targets]) => [number, targets[0]]));
  return { linksByPage, formulaTargets };
}
