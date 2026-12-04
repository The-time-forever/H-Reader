package llmkit

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
)

func TestObservedStreamReadsUsageAfterFinalText(t *testing.T) {
	cfg := openai.DefaultConfig("test")
	cfg.HTTPClient = &http.Client{Transport: toolTestTransport(func(req *http.Request) (*http.Response, error) {
		var body openai.ChatCompletionRequest
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			return nil, err
		}
		if body.StreamOptions == nil || !body.StreamOptions.IncludeUsage {
			t.Fatal("usage was not requested")
		}
		stream := "data: " + `{"choices":[{"delta":{"content":"reply"}}]}` + "\n\n"
		stream += "data: " + `{"choices":[],"usage":{"prompt_tokens":512,"prompt_tokens_details":{"cached_tokens":128}}}` + "\n\n"
		stream += "data: [DONE]\n\n"
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(stream))}, nil
	})}
	client := &Client{client: openai.NewClientWithConfig(cfg), model: "test"}
	for _, withTools := range []bool{false, true} {
		conv := client.NewConversation()
		conv.AddText("question")
		var input int
		var usage *openai.Usage
		ctx := WithRequestObserver(context.Background(), RequestObserver{
			OnInput: func(tokens int) { input = tokens },
			OnUsage: func(value *openai.Usage) { usage = value },
		})
		var err error
		if withTools {
			err = conv.SendToolStream(ctx, ToolStreamOptions{}, func(string) error { return nil })
		} else {
			err = conv.SendStream(ctx, func(string) error { return nil })
		}
		if err != nil || input <= 0 || usage == nil || usage.PromptTokens != 512 ||
			usage.PromptTokensDetails == nil || usage.PromptTokensDetails.CachedTokens != 128 {
			t.Fatalf("withTools=%t input=%d usage=%+v err=%v", withTools, input, usage, err)
		}
	}
}
