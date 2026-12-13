package chat

import (
	"hreader/llmkit"
	"hreader/services/acp/registry"
	"hreader/services/book"
	"hreader/services/config"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type ChatService struct {
	mu             sync.Mutex
	config         *config.Config
	newClient      func(llmkit.Config) (*llmkit.Client, error)
	sidebar        apiRoute
	inline         apiRoute
	notes          *book.NoteService
	streamRequests sync.Map
	pdfCalls       sync.Map
	inlineWriteMu  sync.Mutex
	inlineRequests sync.Map // Absolute session path -> active request.

	acpMu          sync.Mutex
	acpBridgeMu    sync.Mutex
	acpReaperMu    sync.Mutex
	acpReaperStop  chan struct{}
	acpClosed      bool
	acpConnections map[string]*acpChatConnection
	acpPermissions sync.Map // Permission ID -> pending permission
	acpBridge      *pdfMCPBridge
	acpBridgeCmd   string
	acpBridgeArgs  []string
	acpRegistryMu  sync.Mutex
	acpRegistry    *registry.Store
	acpInstalls    sync.Map // Registry ID -> install context cancel function.
	acpStatusMu    sync.Mutex
	acpStatus      map[string]acpRuntimeStatus
	acpTimeouts    acpPromptTimeouts                   // test seam; zero uses defaults
	emitEvent      func(name string, payload any) bool // test seam
}

// emit sends a Wails event, or uses the injected emitter in tests.
func (c *ChatService) emit(name string, payload any) bool {
	if c.emitEvent != nil {
		return c.emitEvent(name, payload)
	}
	app := application.Get()
	if app == nil {
		return false
	}
	return app.Event.Emit(name, payload)
}

type apiRoute struct {
	id     string
	config llmkit.Config
	client *llmkit.Client
}

func NewChatService(notes *book.NoteService) *ChatService {
	service := newChatService(config.GetConfig(), llmkit.NewClient)
	service.notes = notes
	return service
}

func newChatService(cfg *config.Config, newClient func(llmkit.Config) (*llmkit.Client, error)) *ChatService {
	service := &ChatService{config: cfg, newClient: newClient}
	service.applyAPISettingsLocked(cfg.ReadAPISettings())
	return service
}
