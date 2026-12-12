function matchesQuery(item, search) {
  return item.name.toLowerCase().includes(search) ||
    item.id.toLowerCase().includes(search) ||
    (item.description || '').toLowerCase().includes(search);
}

export function filterCatalogAgents(agents, { query = '' } = {}) {
  const list = Array.isArray(agents) ? agents : [];
  const search = query.trim().toLowerCase();
  return search ? list.filter(item => matchesQuery(item, search)) : list;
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

// catalogInstallAction distinguishes a first install from repairing a managed
// version whose files disappeared.
export function catalogInstallAction(item) {
  if (!item?.installable) return '';
  if (!item.installed) return 'install';
  return item.installedReady ? '' : 'reinstall';
}
