package chat

import (
	"context"
	"errors"
	"sync"
)

type chatStreamKey struct{}

type chatStreamRequest struct {
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	saving bool
}

func (c *ChatService) startChatStream(id string, run func(context.Context)) error {
	if id == "" {
		return errors.New("chat stream request ID is required")
	}
	ctx, cancel := context.WithCancel(context.Background())
	request := &chatStreamRequest{cancel: cancel, done: make(chan struct{})}
	if _, exists := c.streamRequests.LoadOrStore(id, request); exists {
		cancel()
		return errors.New("chat stream request is already active")
	}
	go func() {
		defer close(request.done)
		defer cancel()
		defer c.streamRequests.Delete(id)
		run(context.WithValue(ctx, chatStreamKey{}, request))
	}()
	return nil
}

// CancelChatQuestion stops an active stream and waits for it to release its
// session. Once saving starts, the completed round wins the race.
func (c *ChatService) CancelChatQuestion(id string) bool {
	value, ok := c.streamRequests.Load(id)
	if !ok {
		return false
	}
	request := value.(*chatStreamRequest)
	request.mu.Lock()
	if request.saving {
		request.mu.Unlock()
		return false
	}
	request.cancel()
	request.mu.Unlock()
	<-request.done
	return true
}

func beginChatStreamSave(ctx context.Context) error {
	if request, ok := ctx.Value(chatStreamKey{}).(*chatStreamRequest); ok {
		request.mu.Lock()
		defer request.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		request.saving = true
	}
	return ctx.Err()
}
