package chat

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"hreader/services/acp/registry"
	"hreader/services/config"
)

// featuredAgentIDs are the official catalog entries promoted in the UI.
var featuredAgentIDs = map[string]bool{"codex-acp": true, "opencode": true}

// ACPInstallProgress is emitted while an Agent is downloaded and activated.
type ACPInstallProgress struct {
	RegistryID string `json:"registryId"`
	Phase      string `json:"phase"`
	Percent    int    `json:"percent"`
	Message    string `json:"message,omitempty"`
}

// ACPLocalCandidateView is one discovered local launch entry.
type ACPLocalCandidateView struct {
	Kind       string   `json:"kind"`
	Source     string   `json:"source"`
	Name       string   `json:"name"`
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
}

// ACPLocalView shows the best ACP and plain CLI candidates for one Agent.
type ACPLocalView struct {
	RegistryID string                 `json:"registryId,omitempty"`
	Found      bool                   `json:"found"`
	Ready      bool                   `json:"ready"`
	Message    string                 `json:"message,omitempty"`
	CLIHint    string                 `json:"cliHint,omitempty"`
	ACP        *ACPLocalCandidateView `json:"acp,omitempty"`
	CLI        *ACPLocalCandidateView `json:"cli,omitempty"`
}

// ACPCatalogAgentView is one installable registry entry.
type ACPCatalogAgentView struct {
	ID                string       `json:"id"`
	Name              string       `json:"name"`
	Version           string       `json:"version"`
	Description       string       `json:"description,omitempty"`
	Repository        string       `json:"repository,omitempty"`
	Website           string       `json:"website,omitempty"`
	License           string       `json:"license,omitempty"`
	Icon              string       `json:"icon,omitempty"`
	Distribution      string       `json:"distribution"`
	DistributionLabel string       `json:"distributionLabel"`
	ChecksumAvailable bool         `json:"checksumAvailable"`
	Installable       bool         `json:"installable"`
	UnavailableReason string       `json:"unavailableReason,omitempty"`
	InstalledVersion  string       `json:"installedVersion,omitempty"`
	Installed         bool         `json:"installed"`
	InstalledReady    bool         `json:"installedReady"`
	UpdateAvailable   bool         `json:"updateAvailable"`
	Featured          bool         `json:"featured"`
	Local             ACPLocalView `json:"local"`
}

// ACPCatalogView is the platform-filtered registry listing.
type ACPCatalogView struct {
	Agents        []ACPCatalogAgentView `json:"agents"`
	Cached        bool                  `json:"cached"`
	FetchedAt     string                `json:"fetchedAt,omitempty"`
	Warning       string                `json:"warning,omitempty"`
	Platform      string                `json:"platform"`
	NodeAvailable bool                  `json:"nodeAvailable"`
	NpmAvailable  bool                  `json:"npmAvailable"`
}

func (c *ChatService) acpCatalogView(catalog registry.Catalog) ACPCatalogView {
	settings := config.ACPSettings{}
	if c.config != nil {
		settings = c.config.ReadACPSettings()
	}
	store, storeErr := c.acpRegistryStore()
	node, nodeOK := registry.FindNodeRuntime()
	platform := registry.PlatformKey()
	view := ACPCatalogView{
		Agents: make([]ACPCatalogAgentView, 0, len(catalog.Index.Agents)),
		Cached: catalog.Cached, Warning: catalog.Warning, Platform: platform,
		NodeAvailable: nodeOK, NpmAvailable: nodeOK && node.NPM != "",
	}
	if !catalog.FetchedAt.IsZero() {
		view.FetchedAt = catalog.FetchedAt.Format(time.RFC3339)
	}
	for _, agent := range catalog.Index.SortedAgents() {
		entry := ACPCatalogAgentView{
			ID: agent.ID, Name: agent.Name, Version: agent.Version,
			Description: agent.Description, Repository: agent.Repository, Website: agent.Website,
			License: agent.License, Icon: agent.Icon,
			Featured: featuredAgentIDs[agent.ID],
		}
		target, ok := agent.TargetFor(platform)
		if !ok {
			entry.Distribution = ""
			entry.DistributionLabel = "当前平台不可用"
			entry.UnavailableReason = "此 Agent 没有适用于当前平台的安装包。"
			if installed, installedOK := settings.AgentByRegistry(agent.ID); installedOK {
				entry.Installed = true
				entry.InstalledVersion = installed.Version
				entry.UpdateAvailable = installed.Version != "" && installed.Version != agent.Version
				if storeErr == nil {
					entry.InstalledReady = storeFilesPresent(store, installed)
				}
			}
			if registry.SupportsLocal(agent.ID) {
				entry.Local = acpLocalView(registry.DetectLocal(agent.ID))
			}
			if !entry.Installed && !entry.Local.Found {
				continue
			}
			view.Agents = append(view.Agents, entry)
			continue
		}
		entry.Distribution = target.Kind
		entry.ChecksumAvailable = target.ChecksumAvailable()
		entry.Installable, entry.DistributionLabel, entry.UnavailableReason =
			catalogInstallState(target, view.NodeAvailable, view.NpmAvailable)
		if installed, ok := settings.AgentByRegistry(agent.ID); ok {
			entry.Installed = true
			entry.InstalledVersion = installed.Version
			entry.UpdateAvailable = installed.Version != "" && installed.Version != agent.Version
			if storeErr == nil {
				entry.InstalledReady = storeFilesPresent(store, installed)
			}
		}
		if registry.SupportsLocal(agent.ID) {
			entry.Local = acpLocalView(registry.DetectLocal(agent.ID))
		}
		view.Agents = append(view.Agents, entry)
	}
	sort.SliceStable(view.Agents, func(a, b int) bool {
		if view.Agents[a].Featured != view.Agents[b].Featured {
			return view.Agents[a].Featured
		}
		return false
	})
	return view
}

func catalogInstallState(target registry.Target, nodeAvailable, npmAvailable bool) (bool, string, string) {
	switch target.Kind {
	case registry.KindBinary:
		if !target.DirectlyLaunchable() {
			return false, "原生安装包", "此平台的启动命令是命令行脚本，首版暂不支持托管安装。"
		}
		return true, "原生安装包", ""
	case registry.KindNPX:
		if !nodeAvailable {
			return false, "npm", "安装此 Agent 需要 Node.js，请先安装 Node.js 后重试。"
		}
		if !npmAvailable {
			return false, "npm", "已找到 Node.js，但未找到 npm，请修复 Node.js 安装后重试。"
		}
		return true, "npm", ""
	case registry.KindUVX:
		return false, "uvx", "首版尚未支持 uvx 分发，可从本机安装或手动添加启动命令。"
	default:
		return false, "当前平台不可用", "此 Agent 没有适用于当前平台的安装包。"
	}
}

func storeFilesPresent(store *registry.Store, agent config.ACPAgentConfig) bool {
	if store == nil || agent.RegistryID == "" || agent.Version == "" {
		return false
	}
	return store.FilesPresent(agent.RegistryID, agent.Version)
}

func acpLocalView(discovery registry.LocalDiscovery) ACPLocalView {
	view := ACPLocalView{
		RegistryID: discovery.RegistryID, Found: discovery.Found,
		Ready: discovery.Ready, Message: discovery.Message, CLIHint: discovery.CLIHint,
	}
	if len(discovery.ACP) > 0 {
		candidate := discovery.ACP[0]
		view.ACP = &ACPLocalCandidateView{
			Kind: candidate.Kind, Source: candidate.Source, Name: candidate.Name,
			Executable: candidate.Executable, Args: append([]string{}, candidate.Args...),
		}
	}
	if len(discovery.CLI) > 0 {
		candidate := discovery.CLI[0]
		view.CLI = &ACPLocalCandidateView{
			Kind: candidate.Kind, Source: candidate.Source, Name: candidate.Name,
			Executable: candidate.Executable, Args: append([]string{}, candidate.Args...),
		}
	}
	return view
}

func (c *ChatService) loadRegistryTarget(ctx context.Context, registryID string, refresh bool) (*registry.Store, registry.Agent, registry.Target, error) {
	if c.config == nil {
		return nil, registry.Agent{}, registry.Target{}, errors.New("配置尚未加载")
	}
	store, err := c.acpRegistryStore()
	if err != nil {
		return nil, registry.Agent{}, registry.Target{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	var catalog registry.Catalog
	if refresh {
		catalog, err = store.RefreshCatalog(ctx)
	} else {
		catalog, err = store.LoadCatalog(ctx)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, registry.Agent{}, registry.Target{}, errors.New("安装已取消")
		}
		return nil, registry.Agent{}, registry.Target{}, err
	}
	agent, ok := catalog.Index.AgentByID(registryID)
	if !ok {
		return nil, registry.Agent{}, registry.Target{}, errors.New("目录中没有此 Agent，请刷新目录后重试")
	}
	target, ok := agent.TargetFor(registry.PlatformKey())
	if !ok {
		return nil, registry.Agent{}, registry.Target{}, errors.New("此 Agent 没有适用于当前平台的安装包")
	}
	if !target.DirectlyLaunchable() {
		return nil, registry.Agent{}, registry.Target{}, errors.New("此平台的启动命令是命令行脚本，首版暂不支持托管安装")
	}
	if target.Kind == registry.KindUVX {
		return nil, registry.Agent{}, registry.Target{}, errors.New("首版尚未支持 uvx 分发，请使用本机安装或手动添加 Agent")
	}
	return store, agent, target, nil
}

// beginACPOperation reserves the per-registry install slot before any network
// work, so cancellation also works while the catalog is loading.
func (c *ChatService) beginACPOperation(registryID string) (context.Context, func(), error) {
	if strings.TrimSpace(registryID) == "" {
		return nil, nil, errors.New("请选择要安装的 Agent")
	}
	ctx, cancel := context.WithCancel(context.Background())
	if _, loaded := c.acpInstalls.LoadOrStore(registryID, cancel); loaded {
		cancel()
		return nil, nil, errors.New("这个 Agent 正在安装或更新，请稍候")
	}
	return ctx, func() {
		c.acpInstalls.Delete(registryID)
		cancel()
	}, nil
}

func (c *ChatService) emitACPCancel(registryID string) {
	c.emit("acp_install_progress", ACPInstallProgress{
		RegistryID: registryID, Phase: "cancelled", Message: "安装已取消",
	})
}

func (c *ChatService) runRegistryInstall(ctx context.Context, agent registry.Agent, target registry.Target, store *registry.Store) (registry.InstallResult, error) {
	c.emit("acp_install_progress", ACPInstallProgress{
		RegistryID: agent.ID, Phase: registry.PhaseDownload,
		Message: "正在准备 " + agent.Name,
	})
	result, err := store.Install(ctx, agent, target, func(progress registry.Progress) {
		c.emit("acp_install_progress", ACPInstallProgress{
			RegistryID: agent.ID, Phase: progress.Phase,
			Percent: progress.Percent, Message: progress.Message,
		})
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, registry.ErrInstallCancelled) || ctx.Err() != nil {
			c.emitACPCancel(agent.ID)
			return registry.InstallResult{}, errors.New("安装已取消")
		}
		c.emit("acp_install_progress", ACPInstallProgress{
			RegistryID: agent.ID, Phase: "failed", Message: err.Error(),
		})
		return registry.InstallResult{}, err
	}
	return result, nil
}

func (c *ChatService) applyRegistryInstall(registryID string, installed registry.InstallResult) error {
	return c.config.UpdateACPSettings(func(settings *config.ACPSettings) error {
		index := slices.IndexFunc(settings.Agents, func(existing config.ACPAgentConfig) bool {
			return existing.AgentSource() == config.ACPAgentSourceRegistry && existing.RegistryID == registryID
		})
		if index >= 0 {
			settings.Agents[index].Name = installed.Name
			settings.Agents[index].Version = installed.Version
			settings.Agents[index].Executable = ""
			settings.Agents[index].Args = nil
			return nil
		}
		settings.Agents = append(settings.Agents, config.ACPAgentConfig{
			ID: rand.Text(), Name: installed.Name,
			Source: config.ACPAgentSourceRegistry, RegistryID: registryID,
			Version: installed.Version,
		})
		return nil
	})
}

func (c *ChatService) failAppliedInstall(store *registry.Store, registryID string, installed registry.InstallResult, err error) {
	_ = store.RemoveVersion(installed.AgentID, installed.Version)
	c.emit("acp_install_progress", ACPInstallProgress{
		RegistryID: registryID, Phase: "failed", Message: err.Error(),
	})
}
