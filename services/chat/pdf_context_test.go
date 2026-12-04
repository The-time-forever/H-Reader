package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"hreader/llmkit"
)

func TestPDFReferenceCanBeRecalledAndReadAfterSummaryAndReload(t *testing.T) {
	locations := newPDFLocations("document")
	evidence, saved := locations.addSources([]PDFSource{{
		PDFRegion: PDFRegion{Page: 6, Rects: [][4]float64{{50, 100, 250, 112}}}, Text: "Original selected paragraph", BlockID: "B12_saved",
	}}, 0, 3000)
	var summarySawRef, recalledRef, readRef bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req openai.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if !req.Stream {
			summarySawRef = strings.Contains(req.Messages[1].Content, saved[0].Ref)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Earlier discussion about the PDF."}}]}`)
			return
		}
		if !strings.Contains(req.Messages[0].Content, "Paper.pdf") || !strings.Contains(req.Messages[0].Content, "无须用户上传") {
			t.Error("PDF instructions lost during summary, reload or tool execution")
		}
		message := openai.ChatCompletionMessage{Content: "Answer"}
		for _, input := range req.Messages {
			if input.Role == "user" && input.Content == "Restore the original selected paragraph" {
				message = openai.ChatCompletionMessage{ToolCalls: []openai.ToolCall{{ID: "recall", Type: "function", Function: openai.FunctionCall{
					Name: "recall_tool_history", Arguments: `{"turn":1}`,
				}}}}
			}
			if input.ToolCallID == "recall" {
				recalledRef = strings.Contains(input.Content, saved[0].Ref)
				message = openai.ChatCompletionMessage{ToolCalls: []openai.ToolCall{{ID: "read", Type: "function", Function: openai.FunctionCall{
					Name: "read_pdf_blocks", Arguments: `{"page":6,"blockIds":["B12_saved"]}`,
				}}}}
			}
			if input.ToolCallID == "read" {
				message = openai.ChatCompletionMessage{Content: "Restored original paragraph"}
			}
		}
		delta, _ := json.Marshal(message)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":%s}]}\n\ndata: [DONE]\n\n", delta)
	}))
	defer server.Close()
	client, err := llmkit.NewClient(llmkit.Config{APIKey: "test", Model: "test", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	conv := client.NewTracedConversation(nil)
	conv.SetSystemPrompt(pdfSystemPrompt(PDFQuestion{BookPath: "/test/Paper.pdf", DocumentID: "document", PageCount: 9, Tools: true}))
	conv.SetContextBudget(16000, 4)
	conv.SetMaxTokens(300)
	for i := 0; i < 5; i++ {
		conv.AddText(fmt.Sprintf("Question %d", i))
		options := llmkit.ToolStreamOptions{}
		if i == 0 {
			options.Evidence = evidence
		}
		if err := conv.SendToolStream(context.Background(), options, func(string) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	changed, err := conv.CompactHistory(context.Background())
	if err != nil || !changed || !summarySawRef {
		t.Fatalf("summary did not cover the original selection: %v %v", changed, err)
	}
	state, err := conv.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	conv = client.NewTracedConversation(nil)
	if err := conv.ImportJSON(state); err != nil {
		t.Fatal(err)
	}
	conv.SetContextBudget(16000, 4)
	locations = newPDFLocations("document", []ChatMessageRecord{{PDFSources: saved}})
	registry := make(llmkit.ToolRegistry)
	if err := registry.Register(llmkit.Tool{Name: "read_pdf_blocks", Parameters: json.RawMessage(`{"type":"object"}`),
		Run: func(_ context.Context, args json.RawMessage) (llmkit.ToolResult, error) {
			var request struct {
				Page     int
				BlockIDs []string `json:"blockIds"`
			}
			err := json.Unmarshal(args, &request)
			readRef = err == nil && request.Page == 6 && slices.Equal(request.BlockIDs, []string{saved[0].BlockID})
			return llmkit.ToolResult{Text: "Original selected paragraph"}, err
		},
	}); err != nil {
		t.Fatal(err)
	}
	conv.AddText("Restore the original selected paragraph")
	if err := conv.SendToolStream(context.Background(), llmkit.ToolStreamOptions{Registry: registry, Allowed: []string{"read_pdf_blocks"}, RecallHistory: true, MaxCalls: 2}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !recalledRef || !readRef {
		t.Fatalf("recall=%v, read=%v", recalledRef, readRef)
	}
}

func TestPDFReferencesSurviveSessionSaveAndResolveContinuation(t *testing.T) {
	locations := newPDFLocations("document-A")
	offset := 0
	initial := PDFSource{PDFRegion: PDFRegion{Page: 2, Rects: [][4]float64{{50, 100, 250, 112}}, Offset: &offset}, Text: "Selected paragraph",
		After: &PDFLocation{PDFRegion: PDFRegion{Page: 3, Rects: [][4]float64{{50, 700, 250, 712}}, Offset: &offset}}}
	text, sources := locations.addSources([]PDFSource{initial}, 0, 3000)
	if !strings.Contains(text, sources[0].Ref) || !strings.Contains(text, sources[0].After.Ref) || sources[0].Text != "" {
		t.Fatalf("missing reference or duplicate saved text: %s", text)
	}
	// The model may have summarized away the old turn. UI source metadata still
	// persists in the ordinary session file and rebuilds the same resolver.
	file := t.TempDir() + "/session.json"
	if err := writeJSONAtomic(file, []ChatMessageRecord{{Role: "assistant", PDFSources: sources}}); err != nil {
		t.Fatal(err)
	}
	var messages []ChatMessageRecord
	if err := readJSONFile(file, &messages); err != nil {
		t.Fatal(err)
	}
	restored := newPDFLocations("document-A", messages)
	for _, ref := range []string{sources[0].Ref, sources[0].After.Ref} {
		args, err := restored.contextArguments(json.RawMessage(`{"ref":"` + ref + `"}`))
		if err != nil {
			t.Fatal(err)
		}
		var decoded struct {
			Location      PDFLocation
			Before, After int
		}
		if err := json.Unmarshal(args, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.Location.Ref != ref || decoded.Before != 1 || decoded.After != 1 {
			t.Fatalf("bad resolved arguments: %s", args)
		}
	}
	other := newPDFLocations("document-B", messages)
	if _, err := other.contextArguments(json.RawMessage(`{"ref":"` + sources[0].Ref + `"}`)); err == nil {
		t.Fatal("reference crossed documents")
	}
}

func TestPDFContextRejectsInventedReferencesAndBadRanges(t *testing.T) {
	locations := newPDFLocations("document")
	_, sources := locations.addSources([]PDFSource{{PDFRegion: PDFRegion{Page: 1, Rects: [][4]float64{{1, 2, 3, 4}}}, Text: "text"}}, 0, 3000)
	for _, args := range []string{
		`{"ref":"invented"}`, `{"ref":"` + sources[0].Ref + `","before":4}`,
		`{"ref":"` + sources[0].Ref + `","after":-1}`, `{"ref":"` + sources[0].Ref + `","before":1.5}`,
	} {
		if _, err := locations.contextArguments(json.RawMessage(args)); err == nil {
			t.Fatalf("accepted %s", args)
		}
	}
	args, err := locations.contextArguments(json.RawMessage(`{"ref":"` + sources[0].Ref + `","before":0,"after":3}`))
	if err != nil || !strings.Contains(string(args), `"before":0`) {
		t.Fatalf("explicit zero lost: %s, %v", args, err)
	}
}

func TestPDFContextLimitsWholeSourcesAndExposesContinuation(t *testing.T) {
	locations := newPDFLocations("document")
	var input []PDFSource
	for i := 0; i < 5; i++ {
		input = append(input, PDFSource{PDFRegion: PDFRegion{Page: i + 1, Rects: [][4]float64{{1, 2, 3, 4}}}, Text: strings.Repeat("文", 800)})
	}
	text, saved := locations.addSources(input, 3, 3000)
	if len(saved) != 3 || saved[0].ID != "S4" || !saved[2].Truncated || saved[2].After.Page != 4 {
		t.Fatalf("bad truncation: %+v", saved)
	}
	var decoded struct{ Sources []pdfContextExcerpt }
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
		t.Fatal(err)
	}
	if len([]rune(decoded.Sources[0].Text)) != 800 || decoded.Sources[2].AfterRef == "" {
		t.Fatal("source was silently cut or continuation lost")
	}
}

func TestSidebarUsesContextToolsWhileInlineRetainsItsTools(t *testing.T) {
	sidebar := pdfStreamOptions(PDFQuestion{Tools: true, contextReading: true}, "")
	inline := pdfStreamOptions(PDFQuestion{Tools: true}, "")
	if sidebar.MaxCalls != 12 || inline.MaxCalls != 4 {
		t.Fatalf("unexpected call limits: sidebar=%d inline=%d", sidebar.MaxCalls, inline.MaxCalls)
	}
	if status := pdfToolStatus(llmkit.ToolStreamProgress{Phase: llmkit.ToolStreamFinalizing}); status != "正在整理回答" {
		t.Fatalf("unexpected finalizing status: %s", status)
	}
	if !slices.Contains(sidebar.Allowed, "read_pdf_page") || slices.Contains(sidebar.Allowed, "get_pdf_structure") || slices.Contains(sidebar.Allowed, "read_pdf_blocks") || slices.Contains(sidebar.Allowed, "read_pdf_region") {
		t.Fatal(sidebar.Allowed)
	}
	if !slices.Contains(inline.Allowed, "read_pdf_region") || slices.Contains(inline.Allowed, "read_pdf_blocks") {
		t.Fatal(inline.Allowed)
	}
	disabled := pdfStreamOptions(PDFQuestion{contextReading: true}, "selected text")
	if len(disabled.Allowed) != 0 || disabled.Evidence != "selected text" {
		t.Fatal("tools off discarded selection or enabled tools")
	}
}

func TestPDFStructurePreservesBlockMetadataAndPagination(t *testing.T) {
	locations := newPDFLocations("document-A")
	bounds := [4]float64{50, 100, 250, 120}
	next := 24
	input := PDFPageStructure{Page: 3, Version: "blocks-v1", Start: 0, TotalBlocks: 40, NextCursor: &next,
		Blocks: []PDFSource{{PDFRegion: PDFRegion{Page: 3, Rects: [][4]float64{bounds}}, BlockID: "B12_test", Label: "B12", Region: "R1", Kind: "text", Bounds: &bounds, Text: strings.Repeat("字", 200)}},
	}
	text := encodePDFStructures([]PDFPageStructure{input})
	_, saved := locations.addSources(input.Blocks, 3, 3000)
	if len(saved) != 1 || saved[0].ID != "S4" || saved[0].BlockID != "B12_test" || saved[0].Text != "" {
		t.Fatalf("bad saved structure: %+v", saved)
	}
	for _, expected := range []string{`"nextCursor":24`, `"blockId":"B12_test"`, `"region":"R1"`, `"kind":"text"`, `"bounds":[50,100,250,120]`} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing %s in %s", expected, text)
		}
	}
	if strings.Contains(text, strings.Repeat("字", 101)) {
		t.Fatal("preview exceeds limit")
	}
	file := t.TempDir() + "/session.json"
	if err := writeJSONAtomic(file, []ChatMessageRecord{{PDFSources: saved}}); err != nil {
		t.Fatal(err)
	}
	var messages []ChatMessageRecord
	if err := readJSONFile(file, &messages); err != nil {
		t.Fatal(err)
	}
	restored := newPDFLocations("document-A", messages)
	if _, ok := restored.byRef[saved[0].Ref]; !ok || messages[0].PDFSources[0].BlockID != "B12_test" {
		t.Fatal("lost saved block")
	}
}

func TestPDFSidebarScreenshotSchemaAndPermission(t *testing.T) {
	sidebar := pdfStreamOptions(PDFQuestion{Tools: true, Vision: true, contextReading: true}, "")
	inline := pdfStreamOptions(PDFQuestion{Tools: true, Vision: true}, "")
	if !strings.Contains(string(sidebar.Registry["render_pdf_region"].Parameters), `"left"`) {
		t.Fatal("missing half-page screenshot")
	}
	if strings.Contains(string(inline.Registry["render_pdf_region"].Parameters), "blockIds") {
		t.Fatal("changed inline screenshot schema")
	}
	disabled := pdfStreamOptions(PDFQuestion{Tools: true, contextReading: true}, "")
	if slices.Contains(disabled.Allowed, "render_pdf_region") {
		t.Fatal("screenshots enabled without permission")
	}
	for _, name := range []string{"read_pdf_page", "render_pdf_region"} {
		if !json.Valid(sidebar.Registry[name].Parameters) {
			t.Fatal("invalid tool schema")
		}
		if !strings.Contains(pdfToolStatus(llmkit.ToolStreamProgress{Phase: llmkit.ToolStreamReading, ToolName: name, Arguments: json.RawMessage(`{"page":3}`)}), "第 3 页") {
			t.Fatal("missing progress")
		}
	}
}

func TestPDFPageRangeAndContinuationPersist(t *testing.T) {
	offset, next := 6000, 12000
	locations := newPDFLocations("document")
	text, saved := locations.addSources([]PDFSource{{
		PDFRegion: PDFRegion{Page: 3, Offset: &offset, Rects: [][4]float64{{0, 0, 300, 800}}},
		Part:      "left", Layout: "left-right", Text: strings.Repeat("文", 6000), Truncated: true, NextOffset: &next,
	}}, 0, 6000)
	var payload struct{ Sources []pdfContextExcerpt }
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatal(err)
	}
	source := payload.Sources[0]
	if len([]rune(source.Text)) != 6000 || source.Part != "left" || source.Layout != "left-right" || *source.NextOffset != next || *source.Offset != offset {
		t.Fatal("page range or continuation was lost")
	}
	encoded, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	var restored []PDFSource
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if restored[0].Text != "" || restored[0].Part != "left" || *restored[0].NextOffset != next {
		t.Fatal("saved metadata was lost")
	}
	text, _ = locations.addSources([]PDFSource{{PDFRegion: PDFRegion{Page: 3, Offset: &offset}, Part: "left", Text: "abcdef"}}, 0, 3)
	if !strings.Contains(text, `"nextOffset":6003`) {
		t.Fatal("backend truncation cannot be resumed")
	}
	for _, part := range []string{"left", "right", "top", "bottom"} {
		status := pdfToolStatus(llmkit.ToolStreamProgress{Phase: llmkit.ToolStreamReading, ToolName: "read_pdf_page", Arguments: json.RawMessage(fmt.Sprintf(`{"page":3,"part":%q}`, part))})
		if !strings.Contains(status, pdfPartLabel(part)) {
			t.Fatal(status)
		}
	}
}

func TestPDFSystemPromptReflectsDocumentAndToolAvailability(t *testing.T) {
	request := PDFQuestion{BookPath: "/private/papers/论文.pdf", DocumentID: "doc-42", PageCount: 18, Tools: true}
	prompt := pdfSystemPrompt(request)
	for _, want := range []string{"论文.pdf", "doc-42", `"pageCount":18`, "无须用户上传"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("missing %q in PDF prompt", want)
		}
	}
	for _, removed := range []string{"需要查阅内容时直接调用", "不要仅因聊天中没有附件", "只有工具明确报告文档不可用"} {
		if strings.Contains(prompt, removed) {
			t.Fatalf("removed instruction remains: %q", removed)
		}
	}
	if strings.Contains(prompt, "/private/papers") {
		t.Fatal("prompt exposed full local path")
	}
	request.Tools = false
	prompt = pdfSystemPrompt(request)
	if !strings.Contains(prompt, "未启用 PDF 工具") || strings.Contains(prompt, "直接调用") {
		t.Fatal("disabled tools described as available")
	}
}

type pdfSystemPromptRecorder struct {
	system  string
	options llmkit.ToolStreamOptions
}

func (r *pdfSystemPromptRecorder) SetSystemPrompt(text string) { r.system = text }
func (r *pdfSystemPromptRecorder) SendToolStream(_ context.Context, options llmkit.ToolStreamOptions, _ llmkit.StreamCallback) error {
	r.options = options
	return nil
}

func TestSidebarPDFRequestInstallsCurrentSystemInstructions(t *testing.T) {
	service := &ChatService{}
	recorder := &pdfSystemPromptRecorder{}
	request := PDFQuestion{BookPath: "/test/First.pdf", DocumentID: "first", PageCount: 12, Tools: true, contextReading: true}
	if _, err := service.sendPDFQuestion(context.Background(), recorder, request, func(string) error { return nil }, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(recorder.system, "First.pdf") || !strings.Contains(recorder.system, "无须用户上传") || len(recorder.options.Allowed) == 0 {
		t.Fatal("unattached PDF request did not install document access instructions and tools")
	}
	request.BookPath, request.DocumentID, request.Tools = "/test/Second.pdf", "second", false
	if _, err := service.sendPDFQuestion(context.Background(), recorder, request, func(string) error { return nil }, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(recorder.system, "First.pdf") || !strings.Contains(recorder.system, "Second.pdf") || len(recorder.options.Allowed) != 0 {
		t.Fatal("new document or tool availability retained stale instructions")
	}
}

func TestPDFSearchProvenanceSurvivesSavedSources(t *testing.T) {
	locations := newPDFLocations("doc")
	encoded, saved := locations.addSources([]PDFSource{{SourceType: "search", PDFRegion: PDFRegion{Page: 3}, Part: "right", Text: "hit"}}, 0, 6000)
	if !strings.Contains(encoded, `"sourceType":"search"`) {
		t.Fatal("tool evidence lost search provenance")
	}
	data, err := json.Marshal(ChatMessageRecord{Role: "assistant", PDFSources: saved})
	if err != nil {
		t.Fatal(err)
	}
	var restored ChatMessageRecord
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.PDFSources[0].SourceType != "search" || restored.PDFSources[0].Part != "right" {
		t.Fatal("saved search result lost its provenance or position")
	}
}
