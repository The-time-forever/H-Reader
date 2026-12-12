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

// localAgentIDs are the entries with first-release local discovery rules.
var localAgentIDs = map[string]bool{"codex-acp": true, "opencode": true}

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
	Installable       bool         `json:"installable"`
	UnavailableReason string       `json:"unavailableReason,omitempty"`
	InstalledVersion  string       `json:"installedVersion,omitempty"`
	Installed         bool         `json:"installed"`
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

// ListACPRegistry loads the registry catalog, using the local cache first.
func (c *ChatService) ListACPRegistry() (ACPCatalogView, error) {
	store, err := c.acpRegistryStore()
	if err != nil {
		return ACPCatalogView{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	catalog, err := store.LoadCatalog(ctx)
	if err != nil {
		return ACPCatalogView{}, err
	}
	return c.acpCatalogView(catalog), nil
}

// RefreshACPRegistry forces a network refresh of the stable index.
func (c *ChatService) RefreshACPRegistry() (ACPCatalogView, error) {
	store, err := c.acpRegistryStore()
	if err != nil {
		return ACPCatalogView{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	catalog, err := store.RefreshCatalog(ctx)
	if err != nil {
		return ACPCatalogView{}, err
	}
	return c.acpCatalogView(catalog), nil
}

// GetACPLocalDiscovery reports local Codex and OpenCode candidates.
func (c *ChatService) GetACPLocalDiscovery(registryID string) (ACPLocalView, error) {
	registryID = strings.TrimSpace(registryID)
	if registryID == "" {
		return ACPLocalView{}, errors.New("请选择 Agent")
	}
	return acpLocalView(registry.DetectLocal(registryID)), nil
}

func (c *ChatService) acpCatalogView(catalog registry.Catalog) ACPCatalogView {
	settings := config.ACPSettings{}
	if c.config != nil {
		settings = c.config.ReadACPSettings()
	}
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
			Featured: localAgentIDs[agent.ID],
		}
		target, ok := agent.TargetFor(platform)
		if !ok {
			entry.Distribution = ""
			entry.DistributionLabel = "当前平台不可用"
			entry.UnavailableReason = "此 Agent 没有适用于当前平台的安装包。"
		} else {
			entry.Distribution = target.Kind
			entry.Installable, entry.DistributionLabel, entry.UnavailableReason =
				catalogInstallState(target, view.NodeAvailable, view.NpmAvailable)
		}
		if installed, ok := settings.AgentByRegistry(agent.ID); ok {
			entry.Installed = true
			entry.InstalledVersion = installed.Version
			entry.UpdateAvailable = installed.Version != "" && installed.Version != agent.Version
		}
		if entry.Featured {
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
		if strings.TrimSpace(target.Binary.SHA256) == "" {
			return false, "原生安装包", "目录没有提供 SHA-256 校验值，为安全起见暂不安装。"
		}
		if !registry.LaunchesDirectly(target.Binary.Cmd) {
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

func acpLocalView(discovery registry.LocalDiscovery) ACPLocalView {
	view := ACPLocalView{
		RegistryID: discovery.RegistryID, Found: discovery.Found,
		Ready: discovery.Ready, Message: discovery.Message,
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

func (c *ChatService) loadRegistryTarget(registryID string, refresh bool) (*registry.Store, registry.Agent, registry.Target, error) {
	if c.config == nil {
		return nil, registry.Agent{}, registry.Target{}, errors.New("配置尚未加载")
	}
	store, err := c.acpRegistryStore()
	if err != nil {
		return nil, registry.Agent{}, registry.Target{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	var catalog registry.Catalog
	if refresh {
		catalog, err = store.RefreshCatalog(ctx)
	} else {
		catalog, err = store.LoadCatalog(ctx)
	}
	if err != nil {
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
	if target.Kind == registry.KindBinary {
		if strings.TrimSpace(target.Binary.SHA256) == "" {
			return nil, registry.Agent{}, registry.Target{}, registry.ErrInsecureArchive
		}
		if !registry.LaunchesDirectly(target.Binary.Cmd) {
			return nil, registry.Agent{}, registry.Target{}, errors.New("此平台的启动命令是命令行脚本，首版暂不支持托管安装")
		}
	}
	return store, agent, target, nil
}

func (c *ChatService) runRegistryInstall(agent registry.Agent, target registry.Target, store *registry.Store) (registry.InstallResult, error) {
	ctx, cancel := context.WithCancel(context.Background())
	if _, loaded := c.acpInstalls.LoadOrStore(agent.ID, cancel); loaded {
		cancel()
		return registry.InstallResult{}, errors.New("这个 Agent 正在安装或更新，请稍候")
	}
	defer c.acpInstalls.Delete(agent.ID)
	defer cancel()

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
		if errors.Is(err, context.Canceled) || errors.Is(err, registry.ErrInstallCancelled) {
			c.emit("acp_install_progress", ACPInstallProgress{
				RegistryID: agent.ID, Phase: "cancelled", Message: "安装已取消",
			})
			return registry.InstallResult{}, errors.New("安装已取消")
		}
		c.emit("acp_install_progress", ACPInstallProgress{
			RegistryID: agent.ID, Phase: "failed", Message: err.Error(),
		})
		return registry.InstallResult{}, err
	}
	return result, nil
}

// InstallACPAgent downloads, verifies and activates one registry entry, then
// publishes the new agent configuration. Downloads never hold the chat lock.
func (c *ChatService) InstallACPAgent(registryID string) (ACPSettingsView, error) {
	registryID = strings.TrimSpace(registryID)
	store, agent, target, err := c.loadRegistryTarget(registryID, false)
	if err != nil {
		return ACPSettingsView{}, err
	}
	installed, err := c.runRegistryInstall(agent, target, store)
	if err != nil {
		return ACPSettingsView{}, err
	}
	err = c.config.UpdateACPSettings(func(settings *config.ACPSettings) error {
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
	if err != nil {
		// Do not leave an installed version that the settings can never reach.
		_ = store.RemoveVersion(installed.AgentID, installed.Version)
		c.emit("acp_install_progress", ACPInstallProgress{
			RegistryID: registryID, Phase: "failed", Message: err.Error(),
		})
		return ACPSettingsView{}, err
	}
	c.emit("acp_install_progress", ACPInstallProgress{
		RegistryID: registryID, Phase: "done", Percent: 100, Message: "安装完成",
	})
	return c.GetACPSettings(), nil
}

// UpdateACPAgent prepares a newer managed version and then switches the saved
// record. Running sessions keep their already started process.
func (c *ChatService) UpdateACPAgent(id string) (ACPSettingsView, error) {
	if c.config == nil {
		return ACPSettingsView{}, errors.New("配置尚未加载")
	}
	settings := c.config.ReadACPSettings()
	existing, ok := settings.Agent(strings.TrimSpace(id))
	if !ok {
		return ACPSettingsView{}, errors.New("此 Agent 配置已不存在")
	}
	if existing.AgentSource() != config.ACPAgentSourceRegistry {
		return ACPSettingsView{}, errors.New("只有目录安装的 Agent 可以更新")
	}
	store, agent, target, err := c.loadRegistryTarget(existing.RegistryID, true)
	if err != nil {
		return ACPSettingsView{}, err
	}
	if existing.Version == agent.Version {
		if _, resolveErr := store.Resolve(agent.ID, agent.Version); resolveErr == nil {
			return c.GetACPSettings(), nil
		}
	}
	installed, err := c.runRegistryInstall(agent, target, store)
	if err != nil {
		return ACPSettingsView{}, err
	}
	err = c.config.UpdateACPSettings(func(settings *config.ACPSettings) error {
		index := slices.IndexFunc(settings.Agents, func(candidate config.ACPAgentConfig) bool {
			return candidate.ID == existing.ID
		})
		if index < 0 {
			return errors.New("此 Agent 配置已不存在")
		}
		settings.Agents[index].Name = installed.Name
		settings.Agents[index].Version = installed.Version
		return nil
	})
	if err != nil {
		_ = store.RemoveVersion(installed.AgentID, installed.Version)
		c.emit("acp_install_progress", ACPInstallProgress{
			RegistryID: existing.RegistryID, Phase: "failed", Message: err.Error(),
		})
		return ACPSettingsView{}, err
	}
	c.emit("acp_install_progress", ACPInstallProgress{
		RegistryID: existing.RegistryID, Phase: "done", Percent: 100, Message: "更新完成",
	})
	return c.GetACPSettings(), nil
}

// RemoveACPAgent deletes the registration. Managed files are cleaned only for
// registry installations; custom and locally connected entries keep their
// user-owned programs untouched.
func (c *ChatService) RemoveACPAgent(id string) (ACPSettingsView, error) {
	if c.config == nil {
		return ACPSettingsView{}, errors.New("配置尚未加载")
	}
	settings := c.config.ReadACPSettings()
	agent, ok := settings.Agent(strings.TrimSpace(id))
	if !ok {
		return ACPSettingsView{}, errors.New("此 Agent 配置已不存在")
	}
	err := c.config.UpdateACPSettings(func(settings *config.ACPSettings) error {
		index := slices.IndexFunc(settings.Agents, func(existing config.ACPAgentConfig) bool {
			return existing.ID == agent.ID
		})
		if index < 0 {
			return errors.New("此 Agent 配置已不存在")
		}
		settings.Agents = append(settings.Agents[:index], settings.Agents[index+1:]...)
		if settings.DefaultAgent == agent.ID {
			settings.DefaultAgent = ""
		}
		return nil
	})
	if err != nil {
		return ACPSettingsView{}, err
	}
	warning := ""
	if agent.AgentSource() == config.ACPAgentSourceRegistry {
		if store, storeErr := c.acpRegistryStore(); storeErr == nil {
			if removeErr := store.Remove(agent.RegistryID); removeErr != nil {
				warning = "登记已移除，但托管文件清理失败：" + removeErr.Error()
			}
		} else {
			warning = "登记已移除，但托管文件清理失败：" + storeErr.Error()
		}
	}
	view := c.GetACPSettings()
	view.Warning = warning
	return view, nil
}

// ConnectACPLocalAgent saves the best discovered local ACP entry as a locally
// connected agent. It never installs anything.
func (c *ChatService) ConnectACPLocalAgent(registryID string) (ACPSettingsView, error) {
	if c.config == nil {
		return ACPSettingsView{}, errors.New("配置尚未加载")
	}
	registryID = strings.TrimSpace(registryID)
	settings := c.config.ReadACPSettings()
	if installed, ok := settings.AgentByRegistry(registryID); ok {
		view := c.GetACPSettings()
		view.Warning = "已经添加了目录安装的 " + installed.Name + "，无需再连接本机版本。"
		return view, nil
	}
	discovery := registry.DetectLocal(registryID)
	if len(discovery.ACP) == 0 {
		return ACPSettingsView{}, errors.New(discovery.Message)
	}
	candidate := discovery.ACP[0]
	err := c.config.UpdateACPSettings(func(settings *config.ACPSettings) error {
		index := slices.IndexFunc(settings.Agents, func(existing config.ACPAgentConfig) bool {
			return existing.AgentSource() == config.ACPAgentSourceLocal && existing.RegistryID == registryID
		})
		if index >= 0 {
			settings.Agents[index].Name = candidate.Name
			settings.Agents[index].Executable = candidate.Executable
			settings.Agents[index].Args = append([]string{}, candidate.Args...)
			return nil
		}
		settings.Agents = append(settings.Agents, config.ACPAgentConfig{
			ID: rand.Text(), Name: candidate.Name,
			Source: config.ACPAgentSourceLocal, RegistryID: registryID,
			Executable: candidate.Executable, Args: append([]string{}, candidate.Args...),
		})
		return nil
	})
	if err != nil {
		return ACPSettingsView{}, err
	}
	return c.GetACPSettings(), nil
}

// CancelACPAgentInstall stops a running install or update.
func (c *ChatService) CancelACPAgentInstall(registryID string) error {
	value, ok := c.acpInstalls.Load(strings.TrimSpace(registryID))
	if !ok {
		return errors.New("没有正在进行的安装")
	}
	value.(context.CancelFunc)()
	return nil
}
