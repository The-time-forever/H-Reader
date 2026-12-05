/**
 * useChatStream - 流式响应管理 Composable
 * 
 * 职责：
 * - 监听后端推送的流式消息事件（chat_chunk, chat_done, chat_error）
 * - 实时更新 assistant 消息内容
 * - 处理流式响应的生命周期（开始、进行中、完成、错误）
 * - 管理事件订阅和清理
 * - 发送消息并管理流式响应
 * 
 * 工作流程：
 * 1. 用户发送消息 → 创建占位消息 → 调用后端 API
 * 2. 后端通过事件推送分片数据（chat_chunk）
 * 3. 前端逐块更新 assistant 消息内容
 * 4. 后端完成后发送 chat_done 事件
 * 5. 前端刷新会话数据，确保与后端同步
 * 
 * @param {Ref<string>} activeSessionId - 活跃会话 ID
 * @param {Ref<boolean>} sending - 发送状态
 * @param {Ref<Array>} messages - 消息列表
 * @param {Ref<string>} errorMessage - 错误消息
 * @param {Function} loadSession - 加载会话函数
 * @param {Function} refreshSessions - 刷新会话列表函数
 * @param {Function} scrollToBottom - 滚动到底部函数
 * @param {Function} createSession - 创建会话函数
 * @param {Object} props - 组件 props（scopeType, bookPath 等）
 * @param {Ref<string>} draft - 草稿文本
 * @param {Ref<Array>} attachments - 附件列表
 * @returns {Object} 流式响应相关的状态和方法
 */

import { pdfScreenshotRegions } from './pdfScreenshotRegions.js';
import { ref, watch, onBeforeUnmount } from 'vue';
import { Events } from '@wailsio/runtime';
import { createStreamEventBuffer, newStreamRequestID } from './streamChunks.js';
import { ChatService } from '../../../../bindings/hreader/services/chat';
import { listenForPdfTools } from '../../Reader/composables/pdfToolEvents.js';

export function useChatStream(activeSessionId, sending, messages, errorMessage, loadSession, refreshSessions, scrollToBottom, createSession, props, draft, attachments, pdfDraftAnchors, pdfToolsEnabled, pdfVisionEnabled) {
  // ========================================
  // 响应式状态
  // ========================================

  /** 当前流式响应的会话 ID：用于验证事件来源 */
  const streamSessionId = ref('');
  
  /** 当前流式响应的 assistant 消息索引：用于追加内容 */
  const streamAssistantIndex = ref(-1);
  const streamInputEstimate = ref(null);
  let savedMessageActions;
  let pendingAnswer;
  let activePdfRequest;
  let annotationContext;

  /** 事件取消订阅函数列表：用于组件卸载时清理 */
  const eventUnsubscribers = [];
  let acceptChunk;

/**
 * ========================================
 * 8. 流式通信模块
 * ========================================
 * 
 * 这是 ChatPanel 的核心模块，负责与后端的实时通信。
 * 
 * 工作流程：
 * 1. 用户发送消息 → sendMessage()
 * 2. 前端创建 user 和 assistant 占位消息
 * 3. 调用后端 StreamSessionQuestion API
 * 4. 后端在后台 goroutine 中处理，通过事件推送分片
 * 5. 前端监听 chat_chunk 事件，逐块更新 assistant 消息
 * 6. 后端完成后发送 chat_done 事件
 * 7. 前端刷新会话数据，确保与后端同步
 * 
 * 事件类型：
 * - chat_chunk: 带序号的流式分片
 * - chat_done: 完整回复（字符串）
 * - chat_stream_error: 错误消息（字符串）
 */

/**
 * 重置流式发送的前端追踪状态
 * 
 * 在以下情况调用：
 * - 发送完成（成功或失败）
 * - 发生错误
 * - 组件卸载
 */
const resetStreamingState = () => {
  stopStreamEvents();
  pendingAnswer = undefined;
  streamSessionId.value = '';
  streamInputEstimate.value = null;
  streamAssistantIndex.value = -1;
  savedMessageActions = undefined;
  annotationContext = undefined;
  sending.value = false;
};

/**
 * 发送消息 - 核心业务逻辑
 * 
 * 执行流程：
 * 1. 验证输入：文本或附件至少有一个
 * 2. 会话检查：如果没有活跃会话，自动创建新会话
 * 3. 乐观更新：在本地创建 user 和 assistant 占位消息，提供即时反馈
 * 4. 流式追踪：设置 streamSessionId 和 streamAssistantIndex
 * 5. 清理输入：清空草稿及本次发送的附件
 * 6. 滚动定位：滚动到消息底部
 * 7. API 调用：调用后端流式接口 StreamSessionQuestion
 * 8. 错误处理：失败时回滚占位消息，显示错误提示
 * 
 * 设计原则：
 * - 乐观 UI：提前显示占位消息，提升用户体验
 * - 失败回滚：API 调用失败时恢复 UI 状态，保持一致性
 * - 多模态支持：同时支持纯文本、纯图片、图文混合发送
 * 
 * 注意事项：
 * - API 调用可能立即失败（如 API key 未配置）
 * - 也可能在后台异步失败（通过网络事件监听器捕获）
 */
const sendMessage = async ({ content, includeAttachments = true, onSaved, pdfAnchor } = {}) => {
  if (sending.value) return;

  // 步骤 1: 验证输入
  let text = (content ?? draft.value).trim();
  const scopeType = props.scopeType;
  const bookPath = scopeType === 'book' ? props.bookPath : '';
  const anchors = pdfAnchor ? [pdfAnchor] : (content === undefined ? [...pdfDraftAnchors.value] : []);
  const reader = props.readerRef;
  const documentId = bookPath ? reader?.getPdfDocumentId?.() : null;
  const useTools = Boolean(documentId && pdfToolsEnabled.value);
  const outgoingAttachments = includeAttachments ? attachments.value : [];
  
  // 如果只有图片没有文字，自动添加默认提示
  if (!text && outgoingAttachments.length > 0) {
    text = '请解释图片';
  }
  
  if (!text && outgoingAttachments.length === 0) return;

  // 步骤 2: 初始化状态
  errorMessage.value = '';
  sending.value = true;
  
  try {
    // 步骤 3: 确保有活跃会话
    let sessionId = activeSessionId.value;
    if (!sessionId) {
      const summary = await createSession();
      if (!summary) {
        throw new Error('创建会话失败');
      }
      sessionId = summary.session_id;
      activeSessionId.value = sessionId;
    }

    if (scopeType !== props.scopeType || (scopeType === 'book' && bookPath !== props.bookPath)) {
      throw new Error('发送前书籍已切换，请重试。');
    }

    if (anchors.some(anchor => anchor.documentId !== documentId)) throw new Error('PDF 选区已失效，请重新选择。');
    const imageRegions = pdfScreenshotRegions(outgoingAttachments, documentId);
    if (bookPath && (props.bookPath !== bookPath || props.readerRef !== reader)) {
      throw new Error('发送前书籍已切换，请重试。');
    }

    // 步骤 4: 乐观更新 - 创建占位消息
    const localNow = new Date().toISOString();
    
    // 准备附件数据（用于立即显示）- 使用压缩后的图片
    const pendingImages = outgoingAttachments.map((item) => item.compressedDataUrl);
    
    // 创建用户消息（包含附件）
    messages.value.push({ 
      role: 'user', 
      content: text, 
      attachments: pendingImages.length > 0 ? pendingImages : undefined,
      pdfAnchors: anchors.length ? anchors : undefined,
      created_at: localNow 
    });
    
    // 创建 assistant 占位消息
    messages.value.push({ role: 'assistant', content: '', status: '思考中', created_at: localNow });
    
    // 步骤 5: 设置流式追踪状态
    streamSessionId.value = sessionId;
    annotationContext = { bookPath, reader };
    streamAssistantIndex.value = messages.value.length - 1;
    pendingAnswer = messages.value[streamAssistantIndex.value];
    const firstCrop = outgoingAttachments.find(item => item.onSaved);
    const actions = [onSaved, firstCrop?.onSaved].filter(Boolean);
    if (actions.length) savedMessageActions = { scopeType, bookPath, actions };

    // 步骤 6: 清理输入
    if (content === undefined) {
      draft.value = '';
    }
    if (includeAttachments) attachments.value = [];
    
    // 步骤 7: 滚动到底部
    await scrollToBottom(true);

    // 步骤 8: 调用后端流式 API - 发送压缩后的图片
    // 接口仅启动后台任务，发送状态由流式完成或错误事件清除。
    if (bookPath && (props.bookPath !== bookPath || props.readerRef !== reader)) {
      throw new Error('发送前书籍已切换，请重试。');
    }
    const requestID = newStreamRequestID();
    startStreamEvents(requestID);
    if (anchors.length || imageRegions.length || useTools) {
      const controller = new AbortController();
      activePdfRequest = { requestID, controller };
      eventUnsubscribers.push(listenForPdfTools({
        requestID, documentId, bookPath, execute: reader.executePdfTool, signal: controller.signal,
      }));
      await ChatService.StreamPdfSessionQuestion({
        bookPath, sessionId, requestId: requestID, documentId, message: text,
        images: pendingImages, imageRegions, anchors, initial: [],
        pageCount: Number(reader.totalPages) || 0,
        tools: useTools, vision: useTools && pdfVisionEnabled.value,
      });
    } else {
      await ChatService.StreamSessionQuestion(scopeType, bookPath, sessionId, text, pendingImages, requestID);
    }
    if (content === undefined) {
      pdfDraftAnchors.value = pdfDraftAnchors.value.filter(anchor => !anchors.includes(anchor));
    }
  } catch (err) {
    // 错误处理：回滚占位消息
    console.error('sendMessage catch error:', err);
    
    // 移除 assistant 占位消息
    if (streamAssistantIndex.value >= 0 && streamAssistantIndex.value < messages.value.length) {
      messages.value.splice(streamAssistantIndex.value, 1);
      streamAssistantIndex.value = -1;
    }
    
    // 移除 user 占位消息（如果存在）
    if (messages.value.length && messages.value[messages.value.length - 1]?.role === 'user' && messages.value[messages.value.length - 1]?.content === text) {
      messages.value.splice(messages.value.length - 1, 1);
    }
    
    // 重置流式状态
    resetStreamingState();
    
    // 显示错误消息
    const errorMsg = err?.message || String(err) || '发送失败';
    errorMessage.value = `发送失败：${errorMsg}`;
    console.error('sendMessage error:', err);
    if (content !== undefined) throw err;
  }
};

/**
 * 处理流式分片事件
 * 
 * @param {Object} event - Wails 事件对象，data 字段包含分片序号和文本
 */
const onStreamChunk = async (event) => {
  if (!pendingAnswer || !acceptChunk) return;
  const events = acceptChunk(event?.data);
  if (!events.length) return;
  for (const chunk of events) {
    if (chunk.reset) pendingAnswer.content = '';
    if (chunk.status) pendingAnswer.status = chunk.status;
    if (chunk.text) {
      pendingAnswer.content += chunk.text;
      pendingAnswer.status = '';
    }
  }
  if (activeSessionId.value === streamSessionId.value) await scrollToBottom();
};

/**
 * 处理流式完成事件
 * 
 * 流程：
 * 1. 更新 assistant 消息的最终内容（以防分片拼接不完整）
 * 2. 记录完成的会话 ID
 * 3. 重置流式状态
 * 4. 如果完成的是当前活跃会话，重新加载以确保数据一致
 * 5. 刷新会话列表（更新消息计数和时间戳）
 * 
 * @param {Object} event - Wails 事件对象，data 字段包含完整回复
 */
const onStreamDone = async (event) => {
  if (!streamSessionId.value) return;
  stopStreamEvents();

  const full = event?.data;
  if (pendingAnswer && typeof full === 'string') {
    pendingAnswer.content = full;
    pendingAnswer.status = '';
  }

  const doneSessionId = streamSessionId.value;
  const saved = savedMessageActions;
  const pinContext = annotationContext;
  let annotationError;
  if (saved) {
    try {
      // Resolve the index from saved history, which does not include optimistic rows.
      const detail = await ChatService.LoadSession(saved.scopeType, saved.bookPath, doneSessionId);
      const messageIndex = detail.messages.length - 2;
      const message = detail.messages[messageIndex];
      if (message?.role !== 'user') throw new Error('无法定位已保存的用户消息');
      const location = { sessionId: doneSessionId, messageIndex, content: message.content };
      const outcomes = await Promise.allSettled(saved.actions.map(async action => action(location)));
      const failure = outcomes.find(outcome => outcome.status === 'rejected');
      if (failure) throw failure.reason;
    } catch (error) {
      annotationError = `添加选区大头针失败：${error?.message || error}`;
    }
  }
  const shouldReloadActive = activeSessionId.value === doneSessionId;
  resetStreamingState();
  if (shouldReloadActive) {
    await loadSession(doneSessionId, { keepSelection: true });
  }
  await refreshSessions();
  if (pinContext?.bookPath && props.bookPath === pinContext.bookPath && props.readerRef === pinContext.reader) {
    try {
      await pinContext.reader?.loadAnnotations?.();
    } catch (error) {
      annotationError = `刷新大头针失败：${error?.message || error}`;
    }
  }
  if (annotationError) errorMessage.value = annotationError;
};

/**
 * 处理流式错误事件
 * 
 * 清理策略：
 * 1. 显示错误消息
 * 2. 如果 assistant 消息为空，删除占位消息（避免空白气泡）
 * 3. 重置流式状态
 * 4. 刷新会话列表
 * 
 * @param {Object} event - Wails 事件对象，data 字段包含错误信息
 */
const onStreamError = async (event) => {
  const msg = String(event?.data || '流式回复失败');
  console.error('Stream error:', msg);
  console.log('Setting errorMessage to:', msg);
  console.log('Current activeSessionId:', activeSessionId.value);
  console.log('Current streamSessionId:', streamSessionId.value);
  
  // 首先设置错误消息，确保它不会被后续操作清除
  errorMessage.value = msg;
  console.log('errorMessage.value after set:', errorMessage.value);

  const index = streamAssistantIndex.value;
  if (
    activeSessionId.value === streamSessionId.value &&
    index >= 0 &&
    index < messages.value.length &&
    messages.value[index] === pendingAnswer
  ) {
    if (activePdfRequest || !messages.value[index].content || msg.includes('无法处理的工具指令')) {
      messages.value.splice(index, 1);
    } else {
      messages.value[index].status = '';
    }
  }

  resetStreamingState();
  console.log('After resetStreamingState, errorMessage.value:', errorMessage.value);
  // 注意：不要立即调用 refreshSessions，因为它可能会清除 errorMessage
  // 让错误消息保持显示，用户可以手动刷新或重新发送
};

/**
 * 监听消息内容变化
 * 
 * 触发条件：
 * - 流式响应中每个分片的追加
 * 
 * 实现技巧：
 * - 将所有消息内容用特殊字符连接成字符串
 * - 任何内容变化都会改变这个字符串，从而触发 watch
 * 
 * 目的：流式响应时持续滚动，确保用户能看到最新的回复内容
 */
watch(
  () => messages.value.map((item) => item.content || '').join('\u0001'),
  async () => {
    await scrollToBottom();
  }
);


function startStreamEvents(requestID) {
  acceptChunk = createStreamEventBuffer();
  eventUnsubscribers.push(
    Events.On(`chat_chunk:${requestID}`, onStreamChunk),
    Events.On(`chat_context:${requestID}`, ({ data }) => {
      if (Number.isFinite(data)) streamInputEstimate.value = data;
    }),
    Events.On(`chat_done:${requestID}`, onStreamDone),
    Events.On(`chat_stream_error:${requestID}`, onStreamError),
  );
}

function stopStreamEvents() {
  if (activePdfRequest) {
    activePdfRequest.controller.abort();
    void ChatService.CancelPdfQuestion(activePdfRequest.requestID).catch(console.error);
    activePdfRequest = undefined;
  }
  acceptChunk = undefined;
  for (const unsubscribe of eventUnsubscribers.splice(0)) unsubscribe();
}

watch(() => [props.bookPath, props.scopeType, props.readerRef], () => {
  if (activePdfRequest) resetStreamingState();
}, { flush: 'sync' });

onBeforeUnmount(stopStreamEvents);


return {
  streamSessionId,
  streamAssistantIndex,
  streamInputEstimate,
  resetStreamingState,
  sendMessage,
  onStreamChunk,
  onStreamDone,
  onStreamError,
};  


}
