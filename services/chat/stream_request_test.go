package chat

import (
	"context"
	"errors"
	"testing"
)

func TestCancelChatQuestionBeforeSave(t *testing.T) {
	var service ChatService
	saveResult := make(chan error, 1)
	if err := service.startChatStream("stop", func(ctx context.Context) {
		<-ctx.Done()
		saveResult <- beginChatStreamSave(ctx)
	}); err != nil {
		t.Fatal(err)
	}

	if !service.CancelChatQuestion("stop") {
		t.Fatal("expected the stream to be stopped before saving")
	}
	if err := <-saveResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled stream reached save: %v", err)
	}
	if _, ok := service.streamRequests.Load("stop"); ok {
		t.Fatal("stop returned before stream cleanup")
	}
}

func TestCancelChatQuestionAfterSaveStarts(t *testing.T) {
	var service ChatService
	saveStarted := make(chan error, 1)
	release := make(chan struct{})
	defer close(release)
	if err := service.startChatStream("save", func(ctx context.Context) {
		saveStarted <- beginChatStreamSave(ctx)
		<-release
	}); err != nil {
		t.Fatal(err)
	}

	if err := <-saveStarted; err != nil {
		t.Fatal(err)
	}
	if service.CancelChatQuestion("save") {
		t.Fatal("a round already being saved cannot be stopped")
	}
}
