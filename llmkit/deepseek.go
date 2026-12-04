package llmkit

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	openai "github.com/sashabaranov/go-openai"
)

type summaryRequestKey struct{}

// deepSeekHTTPClient adds the provider-specific field that the SDK request lacks.
type deepSeekHTTPClient struct {
	next openai.HTTPDoer
}

func (client deepSeekHTTPClient) Do(request *http.Request) (*http.Response, error) {
	if request.Context().Value(summaryRequestKey{}) != true {
		return client.next.Do(request)
	}

	defer request.Body.Close()
	var payload map[string]json.RawMessage
	if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
		return nil, err
	}
	payload["thinking"] = json.RawMessage(`{"type":"disabled"}`)
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	summary := request.Clone(request.Context())
	summary.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(body)), nil
	}
	summary.Body, _ = summary.GetBody()
	summary.ContentLength = int64(len(body))
	return client.next.Do(summary)
}
