import assert from 'node:assert/strict';
import test from 'node:test';

import {
  catalogUpdateVersion, filterCatalogAgents, hiddenCatalogCount,
  installedAgentFor, localAgentFor,
} from './agentCatalog.js';

const catalog = [
  { id: 'opencode', name: 'OpenCode', description: 'coding agent', featured: true },
  { id: 'codex-acp', name: 'Codex', featured: true, local: { found: true } },
  { id: 'other', name: 'Other Agent', description: 'unrelated' },
  { id: 'installed-only', name: 'Installed Only', installed: true },
];

test('focused catalog keeps recommended, installed and locally found entries', () => {
  assert.deepEqual(filterCatalogAgents(catalog).map(item => item.id), [
    'opencode', 'codex-acp', 'installed-only',
  ]);
  assert.equal(hiddenCatalogCount(catalog, filterCatalogAgents(catalog)), 1);
  assert.equal(hiddenCatalogCount(catalog, filterCatalogAgents(catalog, { showAll: true }), { showAll: true }), 0);
});

test('catalog search matches name, id and description and falls back to a bounded list', () => {
  assert.deepEqual(filterCatalogAgents(catalog, { query: 'codex' }).map(item => item.id), ['codex-acp']);
  assert.deepEqual(filterCatalogAgents(catalog, { query: 'unrelated' }).map(item => item.id), ['other']);
  assert.deepEqual(filterCatalogAgents(catalog, { query: 'OPENCODE' }).map(item => item.id), ['opencode']);
  const plain = Array.from({ length: 12 }, (_, index) => ({ id: `agent-${index}`, name: `Agent ${index}` }));
  assert.equal(filterCatalogAgents(plain).length, 8);
  assert.equal(filterCatalogAgents(plain, { showAll: true }).length, 12);
});

test('installed and locally connected entries are found by registry id', () => {
  const agents = [
    { id: 'a', source: 'registry', registryId: 'codex-acp', version: '1.0.0', status: 'ready' },
    { id: 'b', source: 'local', registryId: 'codex-acp' },
  ];
  assert.equal(installedAgentFor({ id: 'codex-acp' }, agents)?.id, 'a');
  assert.equal(localAgentFor({ id: 'codex-acp' }, agents)?.id, 'b');
  assert.equal(installedAgentFor({ id: 'opencode' }, agents), undefined);
});

test('update version appears only for a different ready registry install', () => {
  const catalogAgents = [
    { id: 'codex-acp', version: '2.0.0' },
    { id: 'opencode', version: '1.0.0' },
  ];
  assert.equal(catalogUpdateVersion({ source: 'registry', registryId: 'codex-acp', version: '1.0.0', status: 'ready' }, catalogAgents), '2.0.0');
  assert.equal(catalogUpdateVersion({ source: 'registry', registryId: 'codex-acp', version: '2.0.0', status: 'ready' }, catalogAgents), '');
  assert.equal(catalogUpdateVersion({ source: 'registry', registryId: 'codex-acp', version: '1.0.0', status: 'missing' }, catalogAgents), '');
  assert.equal(catalogUpdateVersion({ source: 'local', registryId: 'opencode', version: '' }, catalogAgents), '');
});
