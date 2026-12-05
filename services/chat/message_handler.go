// Package chat - 消息处理
//
// message_handler.go 负责消息的发送和流式传输逻辑。
package chat

import (
	"context"
	"errors"
	"fmt"
	"hreader/llmkit"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// ============================================================================
// 同步消息发送
// ============================================================================

// SendMessageInSession 在指定会话中同步发送消息（阻塞直到 LLM 回复）
//
// 参数：
//   - scopeType:  "library" 或 "book"
//   - bookPath:   书籍路径（scopeType=="book" 时必需）
//   - sessionID:  会话 ID
//   - message:    文本消息内容
//   - imagePaths: 附加的图片路径列表（可为 nil）
//
// 流程：
//  1. 从文件加载会话状态（包括 LLMStateJSON 和 Messages）
//  2. 恢复 TracedConversation 对象（从 LLMStateJSON 反序列化）
//  3. 添加图片和文本到消息缓冲
//  4. 调用 LLM API（阻塞最多 120 秒）
//  5. 序列化新状态到文件（原子操作：临时文件 + rename）
//  6. 更新索引（将该会话移到列表顶部）
//
// 返回：
//   - LLM 的完整回复文本
//   - 错误信息（如果 API 调用失败或文件写入失败）
func (c *ChatService) SendMessageInSession(scopeType, bookPath, sessionID, message string, imagePaths []string) (string, error) {
	text := strings.TrimSpace(message)
	if text == "" {
		return "", fmt.Errorf("message cannot be empty")
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	scope, err := c.resolveScope(scopeType, bookPath)
	if err != nil {
		return "", err
	}

	stored, err := c.loadStoredSession(scope, sessionID)
	if err != nil {
		return "", err
	}

	conv, err := c.newSessionConversation(stored.LLMStateJSON)
	if err != nil {
		return "", err
	}

	conv.SetSystemPrompt("")
	conv.SetContextBudget(effectiveSidebarBudget(c.sidebar, stored.ContextBudget), 4)

	for _, imgPath := range imagePaths {
		conv.AddImage(imgPath)
	}

	conv.AddText(text)
	ctx, cancel := context.WithTimeout(context.Background(), chatTimeout)
	defer cancel()

	var usage []ModelRequestUsage
	reply, err := conv.Chat(observeSidebarRequests(ctx, nil, &usage))
	if err != nil {
		return "", err
	}

	state, err := conv.ExportJSON()
	if err != nil {
		return "", err
	}

	// 将用户消息和助手回复添加到消息历史
	now := time.Now().Format(time.RFC3339)
	stored.LLMStateJSON = state
	stored.UpdatedAt = now
	stored.Messages = append(stored.Messages,
		ChatMessageRecord{Role: "user", Content: text, CreatedAt: now},
		ChatMessageRecord{Role: "assistant", Content: reply, ModelUsage: usage, CreatedAt: now},
	)
	stored.MessageCount = len(stored.Messages)
	stored.LastMessagePreview = clippedPreview(reply)

	if err := c.persistSession(scope, stored); err != nil {
		return "", err
	}

	return reply, nil
}

// ============================================================================
// 异步流式消息发送
// ============================================================================

// SendMessageStreamInSession 在指定会话中异步流式发送消息
//
// 与 SendMessageInSession 的区别：
//   - 立即返回（在后台 goroutine 中执行，不阻塞调用者）
//   - 通过 Wails 事件通知前端进度（实时显示回复）
//
// 参数：
//   - scopeType:  作用域类型
//   - bookPath:   书籍路径
//   - sessionID:  会话 ID
//   - message:    文本消息
//   - imagePaths: 图片路径列表
//
// 触发的事件：
//   - "chat_chunk"        (string): 流式回复的每个文本块（实时推送）
//   - "chat_done"         (string): 完整回复（所有块拼接后的最终结果）
//   - "chat_stream_error" (string): 发生错误时的错误信息
//
// 注意：
//   - 即使返回 nil，实际的消息发送可能在后台失败（通过 chat_stream_error 事件通知）
//   - 保存用户消息时会记录附件（imagePaths）
func (c *ChatService) SendMessageStreamInSession(scopeType, bookPath, sessionID, message string, imagePaths []string) error {
	return c.StreamSessionQuestion(scopeType, bookPath, sessionID, message, imagePaths, "")
}

// StreamSessionQuestion sends sequenced chunks and terminal events on request-specific channels.
func (c *ChatService) StreamSessionQuestion(scopeType, bookPath, sessionID, message string, imagePaths []string, requestID string) error {
	return c.streamSessionQuestion(scopeType, bookPath, sessionID, message, imagePaths, requestID, nil, context.Background(), func() {})
}

func (c *ChatService) streamSessionQuestion(scopeType, bookPath, sessionID, message string, imagePaths []string, requestID string, pdf *PDFQuestion, parent context.Context, done func()) error {
	text := strings.TrimSpace(message)
	if text == "" {
		return fmt.Errorf("message cannot be empty")
	}

	emit := func(name string, payload any) {
		if requestID != "" {
			name += ":" + requestID
		}
		_ = application.Get().Event.Emit(name, payload)
	}
	go func() {
		defer done()
		c.mu.Lock()
		defer c.mu.Unlock()

		scope, err := c.resolveScope(scopeType, bookPath)
		if err != nil {
			emit("chat_stream_error", err.Error())
			return
		}

		stored, err := c.loadStoredSession(scope, sessionID)
		if err != nil {
			emit("chat_stream_error", err.Error())
			return
		}

		conv, err := c.newSessionConversation(stored.LLMStateJSON)
		if err != nil {
			emit("chat_stream_error", err.Error())
			return
		}

		if pdf == nil {
			conv.SetSystemPrompt("")
		}
		conv.SetContextBudget(effectiveSidebarBudget(c.sidebar, stored.ContextBudget), 4)

		for _, imgPath := range imagePaths {
			conv.AddImage(imgPath)
		}

		modelText := text
		if pdf != nil {
			pdf.Message = text
			modelText = pdfSelectionMessage(*pdf)
		}
		conv.AddText(modelText)
		ctx, cancel := llmkit.WithStreamTimeouts(parent, streamFirstTimeout, streamIdleTimeout, streamTotalTimeout)
		defer cancel()

		// 流式回调：每收到一个文本块就发送给前端
		var full string
		var sequence int
		emitChunk := func(chunk streamChunk) {
			chunk.Sequence = sequence
			sequence++
			emit("chat_chunk", chunk)
		}
		cb := func(chunk string) error {
			if chunk == "" {
				return nil
			}
			full += chunk
			if requestID == "" {
				emit("chat_chunk", chunk)
			} else {
				emitChunk(streamChunk{Text: chunk})
			}
			return nil
		}

		var usage []ModelRequestUsage
		ctx = observeSidebarRequests(ctx, func(estimated int) {
			emit("chat_context", estimated)
		}, &usage)
		var sources []PDFSource
		var anchors []PDFAnchor
		if pdf != nil {
			anchors = pdf.selectionAnchors()
			sources, err = c.sendPDFQuestion(ctx, conv, *pdf, cb, func(progress llmkit.ToolStreamProgress) {
				if progress.DiscardText {
					full = ""
				}
				emitChunk(streamChunk{Status: pdfToolStatus(progress), Reset: progress.DiscardText})
			})
		} else {
			if requestID != "" {
				ctx = llmkit.WithStreamRetry(ctx, func() {
					full = ""
					emitChunk(streamChunk{Status: "正在重试", Reset: true})
				})
			}
			err = conv.SendStream(ctx, cb)
		}
		if err != nil || ctx.Err() != nil {
			if err == nil {
				err = ctx.Err()
			}
			emit("chat_stream_error", streamErrorMessage(ctx, err))
			return
		}

		state, err := conv.ExportJSON()
		if err != nil {
			emit("chat_stream_error", err.Error())
			return
		}

		// 保存完整的对话历史和 LLM 状态
		now := time.Now()
		timestamp := now.Format(time.RFC3339Nano)
		stored.LLMStateJSON = state
		stored.UpdatedAt = now.Format(time.RFC3339)
		// 保存用户消息时记录附件（图片）
		stored.Messages = append(stored.Messages,
			ChatMessageRecord{Role: "user", Content: text, Attachments: imagePaths, PDFAnchors: anchors, CreatedAt: timestamp},
			ChatMessageRecord{Role: "assistant", Content: full, PDFSources: sources, ModelUsage: usage, CreatedAt: timestamp},
		)
		stored.MessageCount = len(stored.Messages)
		stored.LastMessagePreview = clippedPreview(full)

		autoTitle := shouldGenerateSessionTitle(stored)
		if autoTitle {
			stored.Title = extractTitleFromFirstMessage(text)
		}

		if err := c.persistSession(scope, stored); err != nil {
			emit("chat_stream_error", err.Error())
			return
		}

		emit("chat_done", full)
		if autoTitle {
			job := sessionTitleJob{
				client: c.sidebar.client, scope: scope, sessionID: sessionID,
				fallback: stored.Title, firstReplyAt: timestamp, question: text, answer: full,
			}
			go c.publishSessionTitle(job)
		}
	}()

	return nil
}

func streamErrorMessage(ctx context.Context, err error) string {
	if cause := context.Cause(ctx); errors.Is(cause, context.DeadlineExceeded) {
		return cause.Error()
	}
	return err.Error()
}
