package llmkit

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

var errMalformedToolOutput = errors.New("模型返回了无法处理的工具指令，请重试")

type streamRetryKey struct{}

// WithStreamRetry lets a streaming caller clear provisional text before a retry.
func WithStreamRetry(ctx context.Context, reset func()) context.Context {
	return context.WithValue(ctx, streamRetryKey{}, reset)
}

// Tool markup starts with a reserved DSML prefix, even when the tag is incomplete.
var (
	dsmlToolTag       = regexp.MustCompile(`</?\s*[|｜]\s*[|｜]\s*DSML`)
	incompleteDSMLTag = regexp.MustCompile(`</?\s*[|｜]\s*[|｜]\s*(?:D|DS|DSM)$`)
)

func malformedToolOutput(text string) bool {
	return dsmlToolTag.MatchString(text) || incompleteDSMLTag.MatchString(text)
}

type toolOutput struct {
	pending   string
	malformed bool
}

func (out *toolOutput) push(chunk string, emit StreamCallback) error {
	if out.malformed || chunk == "" {
		return nil
	}
	text := out.pending + chunk
	out.pending = ""
	if dsmlToolTag.MatchString(text) {
		out.malformed = true
		return nil
	}
	if index := strings.LastIndexByte(text, '<'); index >= 0 && couldStartDSML(text[index:]) {
		out.pending = text[index:]
		text = text[:index]
	}
	if text != "" {
		return emit(text)
	}
	return nil
}

func couldStartDSML(text string) bool {
	text = strings.TrimPrefix(text[1:], "/")
	for _, expected := range "||DSML" {
		text = strings.TrimLeft(text, " \t\n\r\f")
		if text == "" {
			return true
		}
		actual, width := utf8.DecodeRuneInString(text)
		if actual != expected && !(expected == '|' && actual == '｜') {
			return false
		}
		text = text[width:]
	}
	return false
}
