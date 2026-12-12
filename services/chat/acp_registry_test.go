package chat

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"hreader/services/acp/registry"
)

func TestACPRegistryInstallLaunchUpdateAndRemove(t *testing.T) {
	peer, _ := buildACPTestBinaries(t)
	logPath := filepath.Join(t.TempDir(), "registry-peer.jsonl")
	archive, sha := zipTestBinary(t, peer)
	binaryName := filepath.Base(peer)

	var indexMu sync.Mutex
	var indexJSON []byte

	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/registry.json":
			indexMu.Lock()
			data := append([]byte(nil), indexJSON...)
			indexMu.Unlock()
			response.Header().Set("Content-Type", "application/json")
			_, _ = response.Write(data)
		case "/peer.zip":
			_, _ = response.Write(archive)
		default:
			http.NotFound(response, request)
		}
	}))
	defer server.Close()

	service := newACPTestService(t)
	storeRoot := t.TempDir()
	service.acpRegistry = registry.NewStore(storeRoot,
		registry.WithIndexURL(server.URL+"/registry.json"),
		registry.WithHTTPClient(server.Client()),
	)

	writeRegistryIndex := func(version string) {
		data, err := json.Marshal(registry.Index{Version: "1.0.0", Agents: []registry.Agent{{
			ID: "codex-acp", Name: "Codex", Version: version,
			Distribution: registry.Distribution{Binary: map[string]registry.BinaryTarget{
				registry.PlatformKey(): {
					Archive: server.URL + "/peer.zip", SHA256: sha,
					Cmd:  "./" + binaryName,
					Args: []string{"--mode=basic", "--log=" + logPath},
				},
			}},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		indexMu.Lock()
		indexJSON = data
		indexMu.Unlock()
	}
	writeRegistryIndex("9.9.9")

	settings, err := service.InstallACPAgent("codex-acp")
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.Agents) != 1 {
		t.Fatalf("unexpected settings: %+v", settings)
	}
	agent := settings.Agents[0]
	if agent.Source != "registry" || agent.RegistryID != "codex-acp" || agent.Version != "9.9.9" || agent.Status != "ready" {
		t.Fatalf("unexpected installed agent: %+v", agent)
	}
	if agent.Executable == "" || !strings.HasSuffix(strings.ToLower(agent.Executable), strings.ToLower(binaryName)) {
		t.Fatalf("unexpected resolved executable: %+v", agent)
	}

	result, err := service.TestACPSavedAgent(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.ProtocolVersion != 1 || result.AgentName != "Synthetic ACP" {
		t.Fatalf("unexpected handshake: %+v", result)
	}

	summary, err := service.CreateSessionWithAgent("library", "", "Registry chat", AgentChoice{Kind: "acp", ProfileID: agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	events := captureEvents(service, nil)
	if err := service.StreamSessionQuestion("library", "", summary.SessionID, "synthetic registry question", nil, "registry-turn"); err != nil {
		t.Fatal(err)
	}
	answer, err := waitStreamResult(t, events, "registry-turn")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(answer, "Mock ACP answer") {
		t.Fatalf("unexpected answer: %q", answer)
	}

	writeRegistryIndex("9.9.10")
	settings, err = service.UpdateACPAgent(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Agents[0].Version != "9.9.10" {
		t.Fatalf("version was not switched: %+v", settings.Agents[0])
	}
	if _, err := service.TestACPSavedAgent(agent.ID); err != nil {
		t.Fatalf("updated agent did not launch: %v", err)
	}
	if err := service.DeleteSession("library", "", summary.SessionID); err != nil {
		t.Fatalf("closing the old session failed: %v", err)
	}
	if _, err := service.SetDefaultACPProfile(agent.ID); err != nil {
		t.Fatal(err)
	}

	settings, err = service.RemoveACPAgent(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.Agents) != 0 || settings.DefaultAgent != "" {
		t.Fatalf("agent registration or default was not removed: %+v", settings)
	}
	newSession, err := service.CreateSession("library", "", "Built-in after removal")
	if err != nil {
		t.Fatal(err)
	}
	if newSession.Agent.Kind != "builtin" {
		t.Fatalf("new session did not fall back to built-in: %+v", newSession.Agent)
	}
	if _, err := service.TestACPSavedAgent(agent.ID); err == nil {
		t.Fatal("removed agent still launches")
	}
	if _, err := os.Stat(filepath.Join(storeRoot, "agents", "codex-acp")); !os.IsNotExist(err) {
		t.Fatalf("managed files were not removed: %v", err)
	}
	service.ServiceShutdown()
}

func TestACPRegistryUpdateKeepsOldVersionForRunningSessions(t *testing.T) {
	peer, _ := buildACPTestBinaries(t)
	archive, sha := zipTestBinary(t, peer)
	binaryName := filepath.Base(peer)
	logPath := filepath.Join(t.TempDir(), "keep-peer.jsonl")

	var indexMu sync.Mutex
	var current []byte
	var archiveUnavailable atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/registry.json":
			indexMu.Lock()
			data := append([]byte(nil), current...)
			indexMu.Unlock()
			_, _ = response.Write(data)
		case "/peer.zip":
			if archiveUnavailable.Load() {
				http.Error(response, "synthetic outage", http.StatusBadGateway)
				return
			}
			_, _ = response.Write(archive)
		default:
			http.NotFound(response, request)
		}
	}))
	defer server.Close()
	setVersion := func(version string) {
		data, err := json.Marshal(registry.Index{Version: "1.0.0", Agents: []registry.Agent{{
			ID: "codex-acp", Name: "Codex", Version: version,
			Distribution: registry.Distribution{Binary: map[string]registry.BinaryTarget{
				registry.PlatformKey(): {
					Archive: server.URL + "/peer.zip", SHA256: sha,
					Cmd: "./" + binaryName, Args: []string{"--mode=basic", "--log=" + logPath},
				},
			}},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		indexMu.Lock()
		current = data
		indexMu.Unlock()
	}
	setVersion("1.0.0")

	service := newACPTestService(t)
	storeRoot := t.TempDir()
	service.acpRegistry = registry.NewStore(storeRoot,
		registry.WithIndexURL(server.URL+"/registry.json"),
		registry.WithHTTPClient(server.Client()),
	)
	settings, err := service.InstallACPAgent("codex-acp")
	if err != nil {
		t.Fatal(err)
	}
	agentID := settings.Agents[0].ID
	setVersion("2.0.0")
	settings, err = service.UpdateACPAgent(agentID)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Agents[0].Version != "2.0.0" {
		t.Fatalf("update did not activate: %+v", settings.Agents[0])
	}
	if _, err := os.Stat(filepath.Join(storeRoot, "agents", "codex-acp", "1.0.0")); err != nil {
		t.Fatalf("previous version was removed during update: %v", err)
	}

	// A failed update must keep the active version usable.
	setVersion("3.0.0")
	archiveUnavailable.Store(true)
	if _, err := service.UpdateACPAgent(agentID); err == nil {
		t.Fatal("update succeeded while the archive was unavailable")
	}
	settings = service.GetACPSettings()
	if settings.Agents[0].Version != "2.0.0" {
		t.Fatalf("failed update changed the active version: %+v", settings.Agents[0])
	}
	if _, err := service.TestACPSavedAgent(agentID); err != nil {
		t.Fatalf("active version became unusable after a failed update: %v", err)
	}
	if _, err := os.Stat(filepath.Join(storeRoot, "agents", "codex-acp", "3.0.0")); !os.IsNotExist(err) {
		t.Fatal("failed update left a partially activated version")
	}
	service.ServiceShutdown()
}

func TestACPRegistryRejectsDuplicateInstall(t *testing.T) {
	peer, _ := buildACPTestBinaries(t)
	archive, sha := zipTestBinary(t, peer)
	binaryName := filepath.Base(peer)
	requestStarted := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseAll := func() { releaseOnce.Do(func() { close(release) }) }
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		requestStarted <- struct{}{}
		<-release
		_, _ = response.Write(archive)
	}))
	defer server.Close()
	defer releaseAll()

	service := newACPTestService(t)
	service.acpRegistry = registry.NewStore(t.TempDir())
	agent := registry.Agent{ID: "codex-acp", Name: "Codex", Version: "1.0.0"}
	target := registry.Target{Kind: registry.KindBinary, Binary: registry.BinaryTarget{
		Archive: server.URL + "/peer.zip", SHA256: sha,
		Cmd: "./" + binaryName, Args: []string{"--mode=basic"},
	}}
	firstDone := make(chan error, 1)
	go func() {
		_, err := service.runRegistryInstall(agent, target, service.acpRegistry)
		firstDone <- err
	}()
	<-requestStarted
	if _, err := service.runRegistryInstall(agent, target, service.acpRegistry); err == nil ||
		!strings.Contains(err.Error(), "正在安装") {
		t.Fatalf("duplicate install was not rejected: %v", err)
	}
	releaseAll()
	if err := <-firstDone; err != nil {
		t.Fatalf("first install failed: %v", err)
	}
	service.ServiceShutdown()
}

func TestACPRemoveKeepsRunningSession(t *testing.T) {
	peer, _ := buildACPTestBinaries(t)
	service := newACPTestService(t)
	logPath := filepath.Join(t.TempDir(), "removed-agent.jsonl")
	profileID := saveACPTestAgent(t, service, peer, "basic", logPath)
	summary, err := service.CreateSessionWithAgent("library", "", "Removed agent chat", AgentChoice{Kind: "acp", ProfileID: profileID})
	if err != nil {
		t.Fatal(err)
	}
	events := captureEvents(service, nil)
	if err := service.StreamSessionQuestion("library", "", summary.SessionID, "first question", nil, "removed-first"); err != nil {
		t.Fatal(err)
	}
	if _, err := waitStreamResult(t, events, "removed-first"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RemoveACPAgent(profileID); err != nil {
		t.Fatal(err)
	}
	events = captureEvents(service, nil)
	if err := service.StreamSessionQuestion("library", "", summary.SessionID, "second question", nil, "removed-second"); err != nil {
		t.Fatal(err)
	}
	answer, err := waitStreamResult(t, events, "removed-second")
	if err != nil {
		t.Fatalf("running session stopped after removing its settings entry: %v", err)
	}
	if !strings.Contains(answer, "Mock ACP answer") {
		t.Fatalf("unexpected answer after removal: %q", answer)
	}
	service.ServiceShutdown()
}

func TestACPConnectLocalAgentAndRemoveKeepsUserBinary(t *testing.T) {
	peer, _ := buildACPTestBinaries(t)
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	localPeer := filepath.Join(binDir, filepath.Base(peer))
	if runtime.GOOS == "windows" {
		localPeer = filepath.Join(binDir, "codex-acp.exe")
	}
	copyTestFile(t, peer, localPeer)
	t.Setenv("PATH", binDir)
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "local"))
	t.Setenv("ProgramFiles", filepath.Join(dir, "program-files"))
	t.Setenv("ProgramFiles(x86)", filepath.Join(dir, "program-files-x86"))
	t.Setenv("npm_config_prefix", filepath.Join(dir, "empty-prefix"))
	t.Setenv("NPM_CONFIG_PREFIX", filepath.Join(dir, "empty-prefix"))

	service := newACPTestService(t)
	settings, err := service.ConnectACPLocalAgent("codex-acp")
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.Agents) != 1 {
		t.Fatalf("unexpected agents: %+v", settings.Agents)
	}
	agent := settings.Agents[0]
	if agent.Source != "local" || agent.RegistryID != "codex-acp" || agent.Executable != localPeer || agent.Status != "ready" {
		t.Fatalf("unexpected local agent: %+v", agent)
	}
	result, err := service.TestACPSavedAgent(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.ProtocolVersion != 1 {
		t.Fatalf("unexpected handshake: %+v", result)
	}
	if _, err := service.RemoveACPAgent(agent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(localPeer); err != nil {
		t.Fatalf("removing a local entry deleted the user's binary: %v", err)
	}
	service.ServiceShutdown()
}

func TestACPConnectLocalRequiresAdapter(t *testing.T) {
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cliName := "codex"
	if runtime.GOOS == "windows" {
		cliName = "codex.exe"
	}
	if err := os.WriteFile(filepath.Join(binDir, cliName), []byte("cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "local"))
	t.Setenv("ProgramFiles", filepath.Join(dir, "program-files"))
	t.Setenv("ProgramFiles(x86)", filepath.Join(dir, "program-files-x86"))
	t.Setenv("npm_config_prefix", filepath.Join(dir, "empty-prefix"))
	t.Setenv("NPM_CONFIG_PREFIX", filepath.Join(dir, "empty-prefix"))

	service := newACPTestService(t)
	discovery, err := service.GetACPLocalDiscovery("codex-acp")
	if err != nil {
		t.Fatal(err)
	}
	if discovery.Ready || discovery.CLI == nil || !strings.Contains(discovery.Message, "需要 ACP 适配器") {
		t.Fatalf("plain CLI was not reported correctly: %+v", discovery)
	}
	if _, err := service.ConnectACPLocalAgent("codex-acp"); err == nil {
		t.Fatal("connecting a plain CLI succeeded")
	}
	service.ServiceShutdown()
}

func TestRealLocalAgentConnect(t *testing.T) {
	registryID := os.Getenv("HREADER_QA_ACP_LOCAL_CONNECT")
	if registryID == "" {
		t.Skip("set HREADER_QA_ACP_LOCAL_CONNECT=codex-acp or opencode to connect and handshake a local agent")
	}
	service := newACPTestService(t)
	if prefix := os.Getenv("HREADER_QA_ACP_NPM_PREFIX"); prefix != "" {
		t.Setenv("npm_config_prefix", prefix)
	}
	settings, err := service.ConnectACPLocalAgent(registryID)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.Agents) != 1 || settings.Agents[0].Source != "local" {
		t.Fatalf("unexpected local settings: %+v", settings)
	}
	result, err := service.TestACPSavedAgent(settings.Agents[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("local handshake %s v%d methods=%v path=%s", result.AgentName, result.ProtocolVersion, result.AuthMethods, settings.Agents[0].Executable)
	service.ServiceShutdown()
}

func TestRealRegistryAgentHandshake(t *testing.T) {
	registryID := os.Getenv("HREADER_QA_ACP_REGISTRY")
	if registryID == "" {
		t.Skip("set HREADER_QA_ACP_REGISTRY=codex-acp or opencode to install and handshake a real agent")
	}
	service := newACPTestService(t)
	settings, err := service.InstallACPAgent(registryID)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.Agents) != 1 {
		t.Fatalf("unexpected installed settings: %+v", settings)
	}
	agent := settings.Agents[0]
	if agent.Status != "ready" || agent.Executable == "" {
		t.Fatalf("installed agent is not ready: %+v", agent)
	}
	result, err := service.TestACPSavedAgent(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("handshake %s v%d methods=%v", result.AgentName, result.ProtocolVersion, result.AuthMethods)
	service.ServiceShutdown()
}

func zipTestBinary(t *testing.T, binaryPath string) ([]byte, string) {
	t.Helper()
	data, err := os.ReadFile(binaryPath)
	if err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	header := &zip.FileHeader{Name: filepath.Base(binaryPath), Method: zip.Deflate}
	header.SetMode(0o755)
	file, err := writer.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(buffer.Bytes())
	return buffer.Bytes(), hex.EncodeToString(hash[:])
}

func copyTestFile(t *testing.T, source, target string) {
	t.Helper()
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(target, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}
