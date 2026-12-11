import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import wails from "@wailsio/runtime/plugins/vite";

function pdfRenderFrameFallback() {
  return {
    name: "pdf-render-frame-fallback",
    transform(code, id) {
      if (!id.endsWith("/pdfjs-dist/build/pdf.mjs")) return;

      // PDF.js does not expose a display-render scheduling option. Keep its
      // display intent and cancellation logic, and replace only its frame calls.
      const schedule = "this.#rAF = window.requestAnimationFrame(";
      const cancel = "window.cancelAnimationFrame(this.#rAF)";
      if (code.split(schedule).length !== 2 || code.split(cancel).length !== 2) {
        this.error("PDF.js render scheduler changed. Review the macOS frame fallback.");
      }
      return `import { schedulePdfRenderFrame, cancelPdfRenderFrame } from "/src/features/Reader/composables/pdfRenderFrame.js";
${code.replace(schedule, "this.#rAF = schedulePdfRenderFrame(")
      .replace(cancel, "cancelPdfRenderFrame(this.#rAF)")}`;
    },
  };
}

export default defineConfig({
  plugins: [vue(), wails("./bindings"), pdfRenderFrameFallback()],
  optimizeDeps: { exclude: ["pdfjs-dist"] },
});
