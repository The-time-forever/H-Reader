import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue';
import { Events } from '@wailsio/runtime';
import { createStreamChunkBuffer, newStreamRequestID } from '../../ChatPanel/composables/streamChunks.js';
import { useChatInput } from '../../ChatPanel/composables/useChatInput';
import { listenForPdfTools } from './pdfToolEvents.js';
import { ChatService } from '../../../../bindings/hreader/services/chat';

export function useInlineAsk(bookPath, getPdfEvidence) {
  const active = ref(null);
  const markers = ref([]);
  const loadError = ref('');
  const sessions = new Map();
  const deletedIds = new Set();
  let bookVersion = 0;
  let nextViewKey = 0;
  const pendingTools = new Set();

  function cancelPendingTools() {
    for (const cancel of pendingTools) cancel();
  }

  onBeforeUnmount(cancelPendingTools);

  watch(bookPath, async (path) => {
    cancelPendingTools();
    const version = ++bookVersion;
    active.value = null;
    markers.value = [];
    sessions.clear();
    deletedIds.clear();
    loadError.value = '';
    if (!path) return;
    try {
      const saved = await ChatService.ListInlineConversations(path);
      if (version !== bookVersion) return;
      const known = new Map(saved.filter(marker => !deletedIds.has(marker.id)).map(marker => [marker.id, marker]));
      for (const marker of markers.value) known.set(marker.id, marker);
      markers.value = [...known.values()];
    } catch (error) {
      if (version === bookVersion) loadError.value = `读取原地问标记失败：${error?.message || error}`;
    }
  }, { immediate: true });

  const markersByPage = computed(() => {
    const groups = new Map();
    for (const marker of markers.value) {
      if (!groups.has(marker.pageNum)) groups.set(marker.pageNum, []);
      groups.get(marker.pageNum).push(marker);
    }
    return groups;
  });

  function createView(anchor, id = '') {
    const sending = ref(false);
    const pasteFeedback = ref('');
    const { attachments, addAttachmentFromDataUrl, handlePaste, removeAttachment } = useChatInput(sending, pasteFeedback);
    const processingPaste = ref(false);

    async function pasteImage(event) {
      if (sending.value || processingPaste.value) {
        event.preventDefault();
        return;
      }
      processingPaste.value = true;
      try {
        await handlePaste(event);
      } finally {
        processingPaste.value = false;
      }
    }

    return reactive({
      key: ++nextViewKey, id, anchor, messages: [], question: '', error: '',
      path: bookPath.value, version: bookVersion, pdfTools: false, pdfVision: false,
      loading: false, loaded: !id, sending,
      attachments, addAttachmentFromDataUrl, pasteImage, removeAttachment, pasteFeedback, processingPaste, pending: null,
    });
  }

  function openNew(anchor, quote) {
    active.value = createView({ ...anchor, quote });
  }

  async function openScreenshot(anchor, dataUrl) {
    const view = createView({ ...anchor, quote: '' });
    await view.addAttachmentFromDataUrl(dataUrl);
    if (view.version === bookVersion) active.value = view;
  }

  async function load(view) {
    if (view.loading || view.loaded) return;
    view.loading = true;
    view.error = '';
    try {
      const saved = await ChatService.LoadInlineConversation(view.path, view.id);
      view.anchor = saved.anchor;
      view.messages = saved.messages;
      view.loaded = true;
    } catch (error) {
      view.error = `读取对话失败：${error?.message || error}`;
    } finally {
      view.loading = false;
    }
  }

  function openSaved(marker) {
    if (deletedIds.has(marker.id)) return;
    let view = sessions.get(marker.id);
    if (!view) {
      const { id, pageNum, x, y } = marker;
      view = createView({ pageNum, x, y, quote: '' }, id);
      sessions.set(id, view);
    }
    active.value = view;
    void load(view);
  }

  async function send(view) {
    const images = view.attachments.map(image => image.compressedDataUrl);
    const question = view.question.trim() || (images.length ? '请解释图片' : '');
    if (!question || view.sending || view.processingPaste || !view.loaded || deletedIds.has(view.id)) return;
    view.sending = true;
    view.error = '';
    view.pasteFeedback = '';
    let unsubscribe;
    let cleanupTools;

    try {
      if (!view.id) {
        const created = await ChatService.CreateInlineConversation(view.path, view.anchor);
        view.id = created.id;
        if (view.version === bookVersion) {
          sessions.set(view.id, view);
          const { pageNum, x, y } = created.anchor;
          markers.value = [...markers.value, { id: view.id, pageNum, x, y }];
        }
      }
      const requestID = newStreamRequestID();
      const acceptChunk = createStreamChunkBuffer();
      view.pending = {
        question: { role: 'user', content: question, attachments: images },
        answer: { role: 'assistant', content: '', streaming: true },
      };
      unsubscribe = Events.On(`inline_chat_chunk:${requestID}`, event => {
        const text = acceptChunk(event.data);
        if (text) view.pending.answer.content += text;
      });
      if (view.version !== bookVersion) return;
      let updated;
      if (view.pdfTools) {
        const evidence = getPdfEvidence();
        const anchor = await evidence.inlineAnchor(view.anchor, view.path);
        if (view.version !== bookVersion) return;
        const controller = new AbortController();
        const stopListening = listenForPdfTools({
          requestID, documentId: anchor.documentId, bookPath: view.path,
          execute: evidence.executeTool, signal: controller.signal,
        });
        const request = ChatService.StreamInlinePdfQuestion({
          requestId: requestID, documentId: anchor.documentId, bookPath: view.path,
          sessionId: view.id, message: question, images, anchor, initial: [],
          tools: true, vision: view.pdfVision,
        });
        cleanupTools = () => {
          controller.abort();
          stopListening();
          pendingTools.delete(cancel);
        };
        const cancel = () => {
          cleanupTools();
          request.cancel();
        };
        pendingTools.add(cancel);
        updated = await request;
      } else {
        updated = await ChatService.StreamInlineQuestion(view.path, view.id, question, images, requestID);
      }
      if (view.version !== bookVersion) return;
      view.messages = updated.messages;
      view.question = '';
      view.attachments = [];
    } catch (error) {
      view.error = `原地问失败：${error?.message || error}`;
    } finally {
      cleanupTools?.();
      unsubscribe?.();
      view.pending = null;
      view.sending = false;
    }
  }

  async function remove(marker) {
    const path = bookPath.value;
    const version = bookVersion;
    await ChatService.DeleteInlineConversation(path, marker.id);
    if (version !== bookVersion || path !== bookPath.value) return false;
    deletedIds.add(marker.id);
    sessions.delete(marker.id);
    markers.value = markers.value.filter(item => item.id !== marker.id);
    if (active.value?.id === marker.id) close();
    return true;
  }

  function close() {
    active.value = null;
  }

  return { active, markersByPage, loadError, openNew, openScreenshot, openSaved, close, send, load, remove };
}
