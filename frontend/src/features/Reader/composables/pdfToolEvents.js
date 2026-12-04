import { Events } from '@wailsio/runtime';
import { ChatService } from '../../../../bindings/hreader/services/chat';

export function listenForPdfTools({ requestID, documentId, bookPath, execute, signal }) {
  return Events.On(`chat_pdf_tool_request:${requestID}`, async ({ data }) => {
    if (signal.aborted || data?.requestId !== requestID || data.documentId !== documentId) return;
    const result = { requestId: requestID, callId: data.callId, documentId, sources: [] };
    try {
      Object.assign(result, await execute(data, bookPath, signal));
    } catch (error) {
      result.error = error?.message || String(error);
    }
    if (!signal.aborted) {
      await ChatService.SubmitPdfToolResult(result).catch(console.error);
    }
  });
}
