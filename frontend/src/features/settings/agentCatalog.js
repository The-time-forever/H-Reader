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

// canInstallCatalogItem reports whether the item needs a first-time install.
export function canInstallCatalogItem(item) {
  return !!item?.installable && !item.installed;
}

// canReinstallCatalogItem reports whether a managed version needs repair.
export function canReinstallCatalogItem(item) {
  return !!item?.installable && !!item.installed && !item.installedReady;
}

// canReinstallAgent reports whether a managed agent can be repaired from the
// catalog. Without a platform entry there is no archive to reinstall.
export function canReinstallAgent(agent, catalogAgents) {
  if (agent.source !== 'registry' || agent.status !== 'missing') return false;
  return canReinstallCatalogItem(catalogAgentFor(agent, catalogAgents));
}

// catalogReinstallHint explains why a missing managed agent cannot be repaired
// from the current catalog.
export function catalogReinstallHint(agent, catalogAgents) {
  if (agent.source !== 'registry' || agent.status !== 'missing' || canReinstallAgent(agent, catalogAgents)) {
    return '';
  }
  return catalogAgentFor(agent, catalogAgents)
    ? '当前平台没有可用的安装包，暂时无法重新安装。'
    : '目录尚未加载或不可用，刷新目录后可尝试重新安装。';
}
