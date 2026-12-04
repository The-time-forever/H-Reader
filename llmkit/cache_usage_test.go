package llmkit

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
)

func TestCacheUsageResponses(t *testing.T) {
	for _, test := range []struct {
		name   string
		fields string
		want   int
		known  bool
	}{
		{"deepseek", `"prompt_cache_hit_tokens":128`, 128, true},
		{"generic", `"prompt_tokens_details":{"cached_tokens":256}`, 256, true},
		{"generic precedence", `"prompt_cache_hit_tokens":128,"prompt_tokens_details":{"cached_tokens":256}`, 256, true},
		{"generic zero precedence", `"prompt_cache_hit_tokens":128,"prompt_tokens_details":{"cached_tokens":0}`, 0, true},
		{"deepseek zero", `"prompt_cache_hit_tokens":0`, 0, true},
		{"missing", `"completion_tokens":12`, 0, false},
		{"null", `"prompt_cache_hit_tokens":null`, 0, false},
		{"invalid", `"prompt_cache_hit_tokens":"128"`, 0, false},
		{"negative", `"prompt_cache_hit_tokens":-1`, 0, false},
		{"other details", `"prompt_cache_hit_tokens":128,"prompt_tokens_details":{"audio_tokens":3}`, 128, true},
	} {
		for _, mode := range []string{"normal", "stream", "tool stream"} {
			t.Run(test.name+"/"+mode, func(t *testing.T) {
				usageJSON := `{"prompt_tokens":512,` + test.fields + `}`
				body := `{"choices":[{"message":{"role":"assistant","content":"reply"}}],"usage":` + usageJSON + `}`
				contentType := "application/json"
				if mode != "normal" {
					contentType = "text/event-stream"
					body = "data: {\"choices\":[{\"delta\":{\"content\":\"reply\"}}]}\r\n\r\n" +
						"data: {\"choices\":[],\"usage\":" + usageJSON + "}\r\n\r\ndata: [DONE]\n\n"
				}
				cfg := openai.DefaultConfig("test")
				cfg.HTTPClient = cacheUsageHTTPClient{next: &http.Client{Transport: toolTestTransport(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{contentType}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}}
				conv := (&Client{client: openai.NewClientWithConfig(cfg), model: "test"}).NewConversation()
				conv.AddText("question")
				var usage *openai.Usage
				ctx := WithRequestObserver(context.Background(), RequestObserver{OnUsage: func(value *openai.Usage) { usage = value }})
				var err error
				var reply string
				callback := func(text string) error { reply += text; return nil }
				switch mode {
				case "normal":
					reply, err = conv.Send(ctx)
				case "stream":
					err = conv.SendStream(ctx, callback)
				case "tool stream":
					err = conv.SendToolStream(ctx, ToolStreamOptions{}, callback)
				}
				if err != nil || reply != "reply" || usage == nil || usage.PromptTokens != 512 {
					t.Fatalf("reply=%q usage=%+v err=%v", reply, usage, err)
				}
				if (usage.PromptTokensDetails != nil) != test.known {
					t.Fatalf("unexpected cache availability: %+v", usage)
				}
				if test.known && usage.PromptTokensDetails.CachedTokens != test.want {
					t.Fatalf("cached=%d want=%d", usage.PromptTokensDetails.CachedTokens, test.want)
				}
				if test.name == "other details" && usage.PromptTokensDetails.AudioTokens != 3 {
					t.Fatal("other usage details were lost")
				}
			})
		}
	}
}

func TestNewClientNormalizesCacheUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"reply"}}],"usage":{"prompt_tokens":512,"prompt_cache_hit_tokens":128}}`)
	}))
	defer server.Close()
	for _, provider := range []ProviderType{ProviderDeepSeek, ProviderOpenAI} {
		t.Run(string(provider), func(t *testing.T) {
			client, err := NewClient(Config{Provider: provider, APIKey: "synthetic", Model: "test", BaseURL: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			conv := client.NewConversation()
			conv.AddText("question")
			var usage *openai.Usage
			ctx := WithRequestObserver(context.Background(), RequestObserver{OnUsage: func(value *openai.Usage) { usage = value }})
			if _, err := conv.Send(ctx); err != nil {
				t.Fatal(err)
			}
			if usage == nil || usage.PromptTokensDetails == nil || usage.PromptTokensDetails.CachedTokens != 128 {
				t.Fatalf("unexpected usage: %+v", usage)
			}
		})
	}
}
