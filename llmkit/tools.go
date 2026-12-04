package llmkit

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	openai "github.com/sashabaranov/go-openai"
)

// ToolRegistry is populated at startup and shared by conversations.
type ToolRegistry map[string]Tool

type Tool struct {
	Name        string
	Description string
	Parameters  json.RawMessage
	Run         func(context.Context, json.RawMessage) (ToolResult, error)
}

type ToolResult struct {
	Text  string
	Image string
}

func (r ToolRegistry) Register(tool Tool) error {
	if tool.Name == "" || tool.Run == nil || !json.Valid(tool.Parameters) {
		return fmt.Errorf("invalid tool definition %q", tool.Name)
	}
	if _, exists := r[tool.Name]; exists {
		return fmt.Errorf("duplicate tool %q", tool.Name)
	}
	tool.Parameters = append(json.RawMessage(nil), tool.Parameters...)
	r[tool.Name] = tool
	return nil
}

func (r ToolRegistry) selectTools(names []string) ([]openai.Tool, map[string]Tool, error) {
	names = append([]string(nil), names...)
	sort.Strings(names)
	selected := make(map[string]Tool, len(names))
	definitions := make([]openai.Tool, 0, len(names))
	for _, name := range names {
		if _, duplicate := selected[name]; duplicate {
			continue
		}
		tool, exists := r[name]
		if !exists {
			return nil, nil, fmt.Errorf("unknown tool %q", name)
		}
		selected[name] = tool
		definitions = append(definitions, openai.Tool{Type: openai.ToolTypeFunction, Function: &openai.FunctionDefinition{
			Name: name, Description: tool.Description, Parameters: tool.Parameters,
		}})
	}
	return definitions, selected, nil
}
