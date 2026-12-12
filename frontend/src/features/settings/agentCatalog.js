const FOCUSED_FALLBACK_COUNT = 8;

function matchesQuery(item, search) {
  return item.name.toLowerCase().includes(search) ||
    item.id.toLowerCase().includes(search) ||
    (item.description || '').toLowerCase().includes(search);
}

export function filterCatalogAgents(agents, { query = '', showAll = false } = {}) {
  const list = Array.isArray(agents) ? agents : [];
  const search = query.trim().toLowerCase();
  if (search) return list.filter(item => matchesQuery(item, search));
  if (showAll) return list;
  const focused = list.filter(item => item.featured || item.installed || item.local?.found);
  return focused.length ? focused : list.slice(0, FOCUSED_FALLBACK_COUNT);
}

export function hiddenCatalogCount(agents, visible, { query = '', showAll = false } = {}) {
  if (query.trim() || showAll) return 0;
  const ids = new Set((visible || []).map(item => item.id));
  return (agents || []).filter(item => !ids.has(item.id)).length;
}

export function installedAgentFor(catalogItem, agents) {
  return (agents || []).find(agent => agent.source === 'registry' && agent.registryId === catalogItem.id);
}

export function localAgentFor(catalogItem, agents) {
  return (agents || []).find(agent => agent.source === 'local' && agent.registryId === catalogItem.id);
}

export function catalogAgentFor(agent, catalogAgents) {
  return (catalogAgents || []).find(item => item.id === agent.registryId);
}

export function catalogUpdateVersion(agent, catalogAgents) {
  if (agent.source !== 'registry' || agent.status === 'missing') return '';
  const item = catalogAgentFor(agent, catalogAgents);
  if (!item || !item.version || item.version === agent.version) return '';
  return item.version;
}
