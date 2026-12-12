package chat

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"hreader/services/acp"
	"hreader/services/config"
)

type ACPAgentInput struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
}

type ACPAgentView struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
}

type ACPSettingsView struct {
	Agents       []ACPAgentView `json:"agents"`
	DefaultAgent string         `json:"defaultAgent"`
}

type ACPTestResult struct {
	AgentName       string `json:"agentName"`
	ProtocolVersion int    `json:"protocolVersion"`
	SupportsImages  bool   `json:"supportsImages"`
	SupportsLoad    bool   `json:"supportsLoad"`
	SupportsResume  bool   `json:"supportsResume"`
}

type CodexACPDetection struct {
	Found      bool     `json:"found"`
	Kind       string   `json:"kind"`
	Name       string   `json:"name"`
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
	Message    string   `json:"message"`
}

const codexACPNPMPackage = "@agentclientprotocol/codex-acp"

// DetectCodexACPAgent looks for a native adapter or the published npm package.
// It never installs or authenticates anything.
func (c *ChatService) DetectCodexACPAgent() CodexACPDetection {
	if native := findNativeCodexACP(); native != "" {
		return CodexACPDetection{
			Found: true, Kind: "native", Name: "Codex ACP",
			Executable: native, Args: []string{},
			Message: "已找到原生 Codex ACP 可执行文件。",
		}
	}
	entry := findNPMCodexACPEntry()
	node := findNodeExecutable()
	switch {
	case entry != "" && node != "":
		return CodexACPDetection{
			Found: true, Kind: "npm", Name: "Codex ACP",
			Executable: node, Args: []string{entry},
			Message: "已找到 npm 安装的 Codex ACP，将通过 node 启动该入口。",
		}
	case entry != "":
		return CodexACPDetection{
			Message: "找到 Codex ACP 入口 " + entry + "，但未找到 node 可执行文件。请安装 Node.js 或手动指定 node.exe。",
		}
	default:
		return CodexACPDetection{
			Message: "未找到 Codex ACP。请先运行 npm install -g @agentclientprotocol/codex-acp@2.14.0，然后重新检测；也可手动选择 node 可执行文件，并将该包的 dist/index.js 填为唯一参数。",
		}
	}
}

func findNativeCodexACP() string {
	for _, name := range []string{"codex-acp", "codex-acp.exe"} {
		path, err := exec.LookPath(name)
		if err != nil || !isNativeExecutable(path) {
			continue
		}
		return path
	}
	return ""
}

func isNativeExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Ext(path), ".exe")
	}
	return info.Mode()&0o111 != 0
}

func findNodeExecutable() string {
	for _, name := range []string{"node", "node.exe"} {
		if path, err := exec.LookPath(name); err == nil && isNativeExecutable(path) {
			return path
		}
	}
	for _, candidate := range []string{
		filepath.Join(os.Getenv("ProgramFiles"), "nodejs", "node.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "nodejs", "node.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "nodejs", "node.exe"),
	} {
		if candidate == "" {
			continue
		}
		if isNativeExecutable(candidate) {
			return candidate
		}
	}
	return ""
}

func findNPMCodexACPEntry() string {
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	var prefixes []string
	addPrefix := func(prefix string) {
		if prefix != "" {
			prefixes = append(prefixes, prefix)
		}
	}
	addPrefix(os.Getenv("npm_config_prefix"))
	addPrefix(os.Getenv("NPM_CONFIG_PREFIX"))
	if base := os.Getenv("APPDATA"); base != "" {
		addPrefix(filepath.Join(base, "npm"))
	}
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		addPrefix(filepath.Join(base, "npm"))
	}
	if base := os.Getenv("ProgramFiles"); base != "" {
		addPrefix(filepath.Join(base, "nodejs"))
	}
	if home != "" {
		addPrefix(filepath.Join(home, ".npm-global"))
		addPrefix(filepath.Join(home, ".local"))
	}
	if runtime.GOOS != "windows" {
		addPrefix("/usr/local")
		addPrefix("/usr")
	}
	var candidates []string
	seen := map[string]bool{}
	add := func(path string) {
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		candidates = append(candidates, path)
	}
	for _, prefix := range prefixes {
		add(filepath.Join(prefix, "node_modules", codexACPNPMPackage, "dist", "index.js"))
		add(filepath.Join(prefix, "lib", "node_modules", codexACPNPMPackage, "dist", "index.js"))
	}
	if cwd != "" {
		add(filepath.Join(cwd, "node_modules", codexACPNPMPackage, "dist", "index.js"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate
		}
	}
	return ""
}

func (c *ChatService) GetACPSettings() ACPSettingsView {
	if c.config == nil {
		return ACPSettingsView{Agents: []ACPAgentView{}}
	}
	return acpSettingsView(c.config.ReadACPSettings())
}

func acpSettingsView(settings config.ACPSettings) ACPSettingsView {
	view := ACPSettingsView{Agents: make([]ACPAgentView, 0, len(settings.Agents)), DefaultAgent: settings.DefaultAgent}
	for _, agent := range settings.Agents {
		view.Agents = append(view.Agents, ACPAgentView{
			ID: agent.ID, Name: agent.Name, Executable: agent.Executable, Args: append([]string{}, agent.Args...),
		})
	}
	if view.DefaultAgent != "" && !slices.ContainsFunc(settings.Agents, func(agent config.ACPAgentConfig) bool {
		return agent.ID == view.DefaultAgent
	}) {
		view.DefaultAgent = ""
	}
	return view
}

func validateACPAgentInput(input ACPAgentInput) (config.ACPAgentConfig, error) {
	agent := config.ACPAgentConfig{
		ID: strings.TrimSpace(input.ID), Name: strings.TrimSpace(input.Name),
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
		if index < 0 {
			agent.ID = rand.Text()
			settings.Agents = append(settings.Agents, agent)
		} else {
			settings.Agents[index] = agent
		}
		return nil
	})
	if err != nil {
		return ACPSettingsView{}, err
	}
	return c.GetACPSettings(), nil
}

func (c *ChatService) DeleteACPAgent(id string) (ACPSettingsView, error) {
	if c.config == nil {
		return ACPSettingsView{}, errors.New("配置尚未加载")
	}
	err := c.config.UpdateACPSettings(func(settings *config.ACPSettings) error {
		index := slices.IndexFunc(settings.Agents, func(old config.ACPAgentConfig) bool {
			return old.ID == id
		})
		if index < 0 {
			return errors.New("此 Agent 配置已不存在")
		}
		settings.Agents = append(settings.Agents[:index], settings.Agents[index+1:]...)
		if settings.DefaultAgent == id {
			settings.DefaultAgent = ""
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

// TestACPAgent starts the configured program and performs only the ACP
// initialize handshake. It is bounded and leaves no session behind.
func (c *ChatService) TestACPAgent(input ACPAgentInput) (ACPTestResult, error) {
	agent, err := validateACPAgentInput(input)
	if err != nil {
		return ACPTestResult{}, err
	}
	workDir, err := c.acpWorkingDirectoryForTest()
	if err != nil {
		return ACPTestResult{}, err
	}
	defer os.RemoveAll(workDir)
	client, err := acp.Start(acp.Options{
		Executable: agent.Executable, Args: agent.Args, Dir: workDir, Env: acpEnvironment(),
	})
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
	}
	if info.AgentInfo != nil {
		result.AgentName = strings.TrimSpace(info.AgentInfo.Title)
		if result.AgentName == "" {
			result.AgentName = info.AgentInfo.Name
		}
	}
	return result, nil
}

func (c *ChatService) defaultAgentChoiceLocked() AgentChoice {
	if c.config == nil {
		return AgentChoice{Kind: agentKindBuiltin}
	}
	id := strings.TrimSpace(c.config.ReadACPSettings().DefaultAgent)
	if id == "" {
		return AgentChoice{Kind: agentKindBuiltin}
	}
	if _, ok := c.config.ReadACPSettings().Agent(id); !ok {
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
