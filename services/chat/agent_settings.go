package chat

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"hreader/services/acp"
	"hreader/services/acp/registry"
	"hreader/services/config"
)

// ACPAgentInput is the custom-agent form payload. Registry installations and
// locally discovered entries are created through their dedicated methods.
type ACPAgentInput struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
}

// ACPAgentView is one added agent in the settings list.
type ACPAgentView struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Source        string   `json:"source"`
	RegistryID    string   `json:"registryId,omitempty"`
	Version       string   `json:"version,omitempty"`
	Executable    string   `json:"executable,omitempty"`
	Args          []string `json:"args"`
	Status        string   `json:"status"`
	LaunchError   string   `json:"launchError,omitempty"`
	LatestVersion string   `json:"latestVersion,omitempty"`
	Unverified    bool     `json:"unverified"`
	SessionReady  bool     `json:"sessionReady"`
	SessionError  string   `json:"sessionError,omitempty"`
	AuthMethods   []string `json:"authMethods"`
	CanEdit       bool     `json:"canEdit"`
	CanUpdate     bool     `json:"canUpdate"`
	CanRemove     bool     `json:"canRemove"`
}

type acpRuntimeStatus struct {
	SessionReady bool
	SessionError string
	AuthMethods  []string
}

func authMethodNames(methods []acp.AuthMethod) []string {
	names := make([]string, 0, len(methods))
	for _, method := range methods {
		name := strings.TrimSpace(method.Name)
		if name == "" {
			name = strings.TrimSpace(method.ID)
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

func (c *ChatService) updateACPRuntimeStatus(profileID string, update func(*acpRuntimeStatus)) {
	if profileID == "" {
		return
	}
	c.acpStatusMu.Lock()
	defer c.acpStatusMu.Unlock()
	if c.acpStatus == nil {
		c.acpStatus = make(map[string]acpRuntimeStatus)
	}
	status := c.acpStatus[profileID]
	update(&status)
	c.acpStatus[profileID] = status
}

func (c *ChatService) setACPSessionStatus(profileID string, ready bool, err error) {
	c.updateACPRuntimeStatus(profileID, func(status *acpRuntimeStatus) {
		status.SessionReady = ready
		status.SessionError = ""
		if err != nil {
			status.SessionError = err.Error()
		}
	})
}

func (c *ChatService) setACPAuthMethods(profileID string, methods []string) {
	c.updateACPRuntimeStatus(profileID, func(status *acpRuntimeStatus) {
		status.AuthMethods = append([]string{}, methods...)
	})
}

func (c *ChatService) runtimeStatusFor(profileID string) acpRuntimeStatus {
	c.acpStatusMu.Lock()
	defer c.acpStatusMu.Unlock()
	status := c.acpStatus[profileID]
	status.AuthMethods = append([]string{}, status.AuthMethods...)
	return status
}

func (c *ChatService) clearACPRuntimeStatus(profileID string) {
	c.acpStatusMu.Lock()
	defer c.acpStatusMu.Unlock()
	delete(c.acpStatus, profileID)
}

// ACPSettingsView is returned by every settings mutation.
type ACPSettingsView struct {
	Agents       []ACPAgentView `json:"agents"`
	DefaultAgent string         `json:"defaultAgent"`
	Warning      string         `json:"warning,omitempty"`
}

// ACPTestResult describes a completed ACP initialize handshake. Session
// readiness and the Agent's own login flow remain separate states.
type ACPTestResult struct {
	AgentName       string   `json:"agentName"`
	ProtocolVersion int      `json:"protocolVersion"`
	SupportsImages  bool     `json:"supportsImages"`
	SupportsLoad    bool     `json:"supportsLoad"`
	SupportsResume  bool     `json:"supportsResume"`
	AuthMethods     []string `json:"authMethods"`
}

func (c *ChatService) GetACPSettings() ACPSettingsView {
	if c.config == nil {
		return ACPSettingsView{Agents: []ACPAgentView{}}
	}
	return c.acpSettingsView(c.config.ReadACPSettings())
}

func (c *ChatService) acpSettingsView(settings config.ACPSettings) ACPSettingsView {
	view := ACPSettingsView{Agents: make([]ACPAgentView, 0, len(settings.Agents)), DefaultAgent: settings.DefaultAgent}
	catalog, hasCatalog := c.cachedACPCatalog()
	for _, agent := range settings.Agents {
		view.Agents = append(view.Agents, c.acpAgentView(agent, catalog, hasCatalog))
	}
	if view.DefaultAgent != "" && !slices.ContainsFunc(settings.Agents, func(agent config.ACPAgentConfig) bool {
		return agent.ID == view.DefaultAgent
	}) {
		view.DefaultAgent = ""
	}
	return view
}

func (c *ChatService) cachedACPCatalog() (registry.Catalog, bool) {
	store, err := c.acpRegistryStore()
	if err != nil {
		return registry.Catalog{}, false
	}
	return store.CachedCatalog()
}

func (c *ChatService) acpAgentView(agent config.ACPAgentConfig, catalog registry.Catalog, hasCatalog bool) ACPAgentView {
	view := ACPAgentView{
		ID: agent.ID, Name: agent.Name, Source: agent.AgentSource(),
		RegistryID: agent.RegistryID, Version: agent.Version,
		Executable: agent.Executable, Args: append([]string{}, agent.Args...),
		Status: "ready", CanEdit: agent.AgentSource() != config.ACPAgentSourceRegistry,
		CanRemove: true, AuthMethods: []string{},
	}
	runtimeStatus := c.runtimeStatusFor(agent.ID)
	view.SessionReady = runtimeStatus.SessionReady
	view.SessionError = runtimeStatus.SessionError
	view.AuthMethods = append(view.AuthMethods, runtimeStatus.AuthMethods...)
	if hasCatalog && agent.RegistryID != "" {
		if entry, ok := catalog.Index.AgentByID(agent.RegistryID); ok {
			view.LatestVersion = entry.Version
			view.CanUpdate = agent.AgentSource() == config.ACPAgentSourceRegistry &&
				entry.Version != "" && entry.Version != agent.Version
		}
	}
	if agent.AgentSource() == config.ACPAgentSourceRegistry {
		store, err := c.acpRegistryStore()
		if err != nil {
			view.Status = "missing"
			view.LaunchError = err.Error()
			return view
		}
		installed, err := store.Resolve(agent.RegistryID, agent.Version)
		if err != nil {
			view.Status = "missing"
			view.Executable = ""
			view.Args = []string{}
			if errors.Is(err, registry.ErrNotInstalled) {
				view.LaunchError = "安装文件缺失，请重新安装或移除"
			} else {
				view.LaunchError = err.Error()
			}
			return view
		}
		view.Executable = installed.Executable
		view.Args = append([]string{}, installed.Args...)
		view.Unverified = installed.Unverified
		return view
	}
	if !executableAvailable(agent.Executable) {
		view.Status = "missing"
		view.LaunchError = "找不到可执行文件，请检查路径或重新编辑"
	}
	return view
}

func executableAvailable(executable string) bool {
	executable = strings.TrimSpace(executable)
	if executable == "" {
		return false
	}
	if filepath.IsAbs(executable) || strings.ContainsAny(executable, `/\`) {
		info, err := os.Stat(executable)
		return err == nil && info.Mode().IsRegular()
	}
	_, err := exec.LookPath(executable)
	return err == nil
}

func validateACPAgentInput(input ACPAgentInput) (config.ACPAgentConfig, error) {
	agent := config.ACPAgentConfig{
		ID: strings.TrimSpace(input.ID), Name: strings.TrimSpace(input.Name),
		Source:     config.ACPAgentSourceCustom,
		Executable: strings.TrimSpace(input.Executable), Args: []string{},
	}
	if agent.Name == "" || agent.Executable == "" {
		return agent, errors.New("请填写 Agent 名称和可执行文件")
	}
	if strings.ContainsRune(agent.Executable, 0) {
		return agent, errors.New("可执行文件包含无效字符")
	}
	for _, arg := range input.Args {
		if arg == "" {
			continue
		}
		if strings.ContainsRune(arg, 0) {
			return agent, errors.New("启动参数包含无效字符")
		}
		agent.Args = append(agent.Args, arg)
	}
	return agent, nil
}

func (c *ChatService) SaveACPAgent(input ACPAgentInput) (ACPSettingsView, error) {
	if c.config == nil {
		return ACPSettingsView{}, errors.New("配置尚未加载")
	}
	agent, err := validateACPAgentInput(input)
	if err != nil {
		return ACPSettingsView{}, err
	}
	err = c.config.UpdateACPSettings(func(settings *config.ACPSettings) error {
		index := slices.IndexFunc(settings.Agents, func(old config.ACPAgentConfig) bool {
			return old.ID == agent.ID
		})
		if agent.ID != "" && index < 0 {
			return errors.New("此 Agent 配置已不存在，请重新打开设置")
		}
		if index >= 0 && settings.Agents[index].AgentSource() == config.ACPAgentSourceRegistry {
			return errors.New("目录安装的 Agent 不能手动编辑；请使用更新或移除")
		}
		if index < 0 {
			agent.ID = rand.Text()
			settings.Agents = append(settings.Agents, agent)
		} else {
			// Keep the locally connected source so the UI still shows where the
			// command came from. Custom entries stay custom.
			if settings.Agents[index].AgentSource() == config.ACPAgentSourceLocal {
				agent.Source = config.ACPAgentSourceLocal
				agent.RegistryID = settings.Agents[index].RegistryID
			}
			settings.Agents[index] = agent
		}
		return nil
	})
	if err != nil {
		return ACPSettingsView{}, err
	}
	return c.GetACPSettings(), nil
}

// SetDefaultACPProfile selects the shared default for new sidebar chats.
// An empty ID selects the built-in agent.
func (c *ChatService) SetDefaultACPProfile(id string) (ACPSettingsView, error) {
	if c.config == nil {
		return ACPSettingsView{}, errors.New("配置尚未加载")
	}
	id = strings.TrimSpace(id)
	err := c.config.UpdateACPSettings(func(settings *config.ACPSettings) error {
		if id != "" {
			if _, ok := settings.Agent(id); !ok {
				return errors.New("此 Agent 配置已不存在")
			}
		}
		settings.DefaultAgent = id
		return nil
	})
	if err != nil {
		return ACPSettingsView{}, err
	}
	return c.GetACPSettings(), nil
}

// TestACPAgent starts the entered command and performs only the ACP
// initialize handshake. It is bounded and leaves no session behind.
func (c *ChatService) TestACPAgent(input ACPAgentInput) (ACPTestResult, error) {
	agent, err := validateACPAgentInput(input)
	if err != nil {
		return ACPTestResult{}, err
	}
	launch, err := c.resolveACPAgentLaunch(agent)
	if err != nil {
		return ACPTestResult{}, err
	}
	return c.testACPLaunch(agent.Name, launch)
}

// TestACPSavedAgent tests an already added agent, using the same launch
// resolution as real chat sessions.
func (c *ChatService) TestACPSavedAgent(id string) (ACPTestResult, error) {
	if c.config == nil {
		return ACPTestResult{}, errors.New("配置尚未加载")
	}
	agent, ok := c.config.ReadACPSettings().Agent(strings.TrimSpace(id))
	if !ok {
		return ACPTestResult{}, errors.New("此 Agent 配置已不存在")
	}
	launch, err := c.resolveACPAgentLaunch(agent)
	if err != nil {
		return ACPTestResult{}, err
	}
	result, err := c.testACPLaunch(agent.Name, launch)
	if err == nil {
		c.setACPAuthMethods(agent.ID, result.AuthMethods)
	} else {
		c.setACPAuthMethods(agent.ID, nil)
	}
	return result, err
}

func (c *ChatService) testACPLaunch(agentName string, launch acpLaunchSpec) (ACPTestResult, error) {
	workDir, err := c.acpWorkingDirectoryForTest()
	if err != nil {
		return ACPTestResult{}, err
	}
	defer os.RemoveAll(workDir)
	client, err := acp.Start(acpOptionsForLaunch(launch, workDir))
	if err != nil {
		return ACPTestResult{}, err
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	info, err := client.Initialize(ctx)
	if err != nil {
		return ACPTestResult{}, err
	}
	result := ACPTestResult{
		ProtocolVersion: info.ProtocolVersion,
		SupportsImages:  info.AgentCapabilities.PromptCapabilities.Image,
		SupportsLoad:    info.AgentCapabilities.LoadSession,
		SupportsResume:  info.AgentCapabilities.SessionCapabilities.SupportsResume(),
		AuthMethods:     []string{},
	}
	for _, method := range info.AuthMethods {
		name := strings.TrimSpace(method.Name)
		if name == "" {
			name = strings.TrimSpace(method.ID)
		}
		if name != "" {
			result.AuthMethods = append(result.AuthMethods, name)
		}
	}
	result.AgentName = strings.TrimSpace(agentName)
	if info.AgentInfo != nil {
		if title := strings.TrimSpace(info.AgentInfo.Title); title != "" {
			result.AgentName = title
		} else if info.AgentInfo.Name != "" {
			result.AgentName = info.AgentInfo.Name
		}
	}
	return result, nil
}

func (c *ChatService) defaultAgentChoiceLocked() AgentChoice {
	if c.config == nil {
		return AgentChoice{Kind: agentKindBuiltin}
	}
	settings := c.config.ReadACPSettings()
	id := strings.TrimSpace(settings.DefaultAgent)
	if id == "" {
		return AgentChoice{Kind: agentKindBuiltin}
	}
	if _, ok := settings.Agent(id); !ok {
		return AgentChoice{Kind: agentKindBuiltin}
	}
	return AgentChoice{Kind: agentKindACP, ProfileID: id}
}

func (c *ChatService) normalizeAgentChoice(choice AgentChoice) (AgentChoice, error) {
	kind := strings.ToLower(strings.TrimSpace(choice.Kind))
	if kind == "" {
		kind = agentKindBuiltin
	}
	switch kind {
	case agentKindBuiltin:
		return AgentChoice{Kind: agentKindBuiltin}, nil
	case agentKindACP:
		profileID := strings.TrimSpace(choice.ProfileID)
		if profileID == "" {
			return AgentChoice{}, errors.New("请选择外部 Agent")
		}
		if c.config == nil {
			return AgentChoice{}, errors.New("外部 Agent 配置尚未加载")
		}
		if _, ok := c.config.ReadACPSettings().Agent(profileID); !ok {
			return AgentChoice{}, errors.New("此外部 Agent 配置已不存在，请在设置中重新选择")
		}
		return AgentChoice{Kind: agentKindACP, ProfileID: profileID}, nil
	default:
		return AgentChoice{}, fmt.Errorf("不支持的 Agent 类型：%s", choice.Kind)
	}
}

func (c *ChatService) agentInfo(stored *storedChatSession) AgentInfo {
	kind := strings.ToLower(strings.TrimSpace(stored.AgentKind))
	if kind != agentKindACP {
		kind = agentKindBuiltin
	}
	info := AgentInfo{
		Kind: kind, ProfileID: stored.AgentProfileID,
		Pinned:        stored.AgentPinned || stored.MessageCount > 0 || len(stored.Messages) > 0,
		RestoreFailed: stored.ACPRestoreFailed,
	}
	if kind == agentKindBuiltin {
		info.Name = "H-Reader 内置"
		return info
	}
	info.Name = "外部 Agent"
	if c.config != nil {
		if agent, ok := c.config.ReadACPSettings().Agent(stored.AgentProfileID); ok {
			info.Name = agent.Name
		}
	}
	return info
}

// pinSessionAgentLocked pins the selected agent when a turn is dispatched,
// even if the subsequent request is cancelled or fails before an answer.
func (c *ChatService) pinSessionAgentLocked(scope *chatScopeMeta, stored *storedChatSession) error {
	if stored.AgentPinned {
		return nil
	}
	stored.AgentPinned = true
	if err := c.persistSession(scope, stored); err != nil {
		stored.AgentPinned = false
		return err
	}
	return nil
}

func (c *ChatService) SetSessionAgent(scopeType, bookPath, sessionID string, choice AgentChoice) (ChatSessionSummary, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	scope, err := c.resolveScope(scopeType, bookPath)
	if err != nil {
		return ChatSessionSummary{}, err
	}
	stored, err := c.loadStoredSession(scope, sessionID)
	if err != nil {
		return ChatSessionSummary{}, err
	}
	if stored.AgentPinned || stored.MessageCount > 0 || len(stored.Messages) > 0 {
		return ChatSessionSummary{}, errors.New("会话已经开始，无法更换 Agent")
	}
	normalized, err := c.normalizeAgentChoice(choice)
	if err != nil {
		return ChatSessionSummary{}, err
	}
	if stored.ACPSessionID != "" {
		c.closeACPConnectionLocked(acpSessionKey(scope, sessionID))
		stored.ACPSessionID = ""
		stored.ACPRestoreFailed = false
	}
	stored.AgentKind = normalized.Kind
	stored.AgentProfileID = normalized.ProfileID
	stored.AgentPinned = false
	if err := c.persistSession(scope, stored); err != nil {
		return ChatSessionSummary{}, err
	}
	return c.summaryFromStoredSession(stored), nil
}

// Registry and install settings endpoints.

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

// InstallACPAgent downloads, verifies and activates one registry entry, then
// publishes the new agent configuration. Downloads never hold the chat lock.
func (c *ChatService) InstallACPAgent(registryID string) (ACPSettingsView, error) {
	registryID = strings.TrimSpace(registryID)
	ctx, done, err := c.beginACPOperation(registryID)
	if err != nil {
		return ACPSettingsView{}, err
	}
	defer done()
	store, agent, target, err := c.loadRegistryTarget(ctx, registryID, false)
	if err != nil {
		if ctx.Err() != nil {
			c.emitACPCancel(registryID)
			return ACPSettingsView{}, errors.New("安装已取消")
		}
		return ACPSettingsView{}, err
	}
	installed, err := c.runRegistryInstall(ctx, agent, target, store)
	if err != nil {
		return ACPSettingsView{}, err
	}
	if err := c.applyRegistryInstall(registryID, installed); err != nil {
		c.failAppliedInstall(store, registryID, installed, err)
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
	ctx, done, err := c.beginACPOperation(existing.RegistryID)
	if err != nil {
		return ACPSettingsView{}, err
	}
	defer done()
	store, agent, target, err := c.loadRegistryTarget(ctx, existing.RegistryID, true)
	if err != nil {
		if ctx.Err() != nil {
			c.emitACPCancel(existing.RegistryID)
			return ACPSettingsView{}, errors.New("安装已取消")
		}
		return ACPSettingsView{}, err
	}
	if existing.Version == agent.Version {
		if _, resolveErr := store.Resolve(agent.ID, agent.Version); resolveErr == nil {
			return c.GetACPSettings(), nil
		}
	}
	installed, err := c.runRegistryInstall(ctx, agent, target, store)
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
		c.failAppliedInstall(store, existing.RegistryID, installed, err)
		return ACPSettingsView{}, err
	}
	c.setACPSessionStatus(existing.ID, false, nil)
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
	c.clearACPRuntimeStatus(agent.ID)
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
