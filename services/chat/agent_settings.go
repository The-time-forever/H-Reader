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
	CanEdit       bool     `json:"canEdit"`
	CanUpdate     bool     `json:"canUpdate"`
	CanRemove     bool     `json:"canRemove"`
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

// CodexACPDetection is kept for the existing settings API and Codex preset.
type CodexACPDetection struct {
	Found      bool     `json:"found"`
	Kind       string   `json:"kind"`
	Name       string   `json:"name"`
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
	Message    string   `json:"message"`
}

// DetectCodexACPAgent looks for a native adapter or the published npm package.
// It never installs or authenticates anything.
func (c *ChatService) DetectCodexACPAgent() CodexACPDetection {
	discovery := registry.DetectLocal("codex-acp")
	if len(discovery.ACP) > 0 {
		candidate := discovery.ACP[0]
		kind := "native"
		if candidate.Source == "npm" {
			kind = "npm"
		}
		return CodexACPDetection{
			Found: true, Kind: kind, Name: "Codex ACP",
			Executable: candidate.Executable, Args: append([]string{}, candidate.Args...),
			Message: discovery.Message,
		}
	}
	if len(discovery.CLI) > 0 {
		return CodexACPDetection{Message: discovery.Message + "（" + discovery.CLI[0].Executable + "）"}
	}
	return CodexACPDetection{Message: discovery.Message}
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
		CanRemove: true,
	}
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
			// Editing a locally connected entry turns it into a custom command.
			settings.Agents[index] = agent
		}
		return nil
	})
	if err != nil {
		return ACPSettingsView{}, err
	}
	return c.GetACPSettings(), nil
}

// DeleteACPAgent keeps the previous API name and now also removes managed
// files for registry installations.
func (c *ChatService) DeleteACPAgent(id string) (ACPSettingsView, error) {
	return c.RemoveACPAgent(id)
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
	return c.testACPLaunch(agent.Name, launch)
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
