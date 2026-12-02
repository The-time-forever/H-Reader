import { shallowReactive, nextTick, ref, onBeforeUnmount } from "vue";
import 'pdfjs-dist';
import { TextLayerBuilder } from 'pdfjs-dist/web/pdf_viewer.mjs';

/**
 * usePdfPages - PDF 页面管理与渲染 Composable
 * 
 * 负责管理 PDF 页面的生命周期、渲染和性能优化，包括：
 * - 页面 DOM 引用管理
 * - 懒加载和交叉观察器
 * - Canvas 渲染和文本层生成
 * - 高分辨率屏幕适配
 */
export function usePdfPages(
    pdfDoc,           // PDF 文档对象
    totalPages,       // 总页数
    readerContainer,  // 阅读器容器元素
    pdfCanvas,        // PDF 画布容器元素
) {
    const pageCanvasRefs = {};      // 页面 Canvas 引用集合
    const pageTextLayerRefs = {};   // 页面文本层引用集合
    const pageContainerRefs = {};   // 页面容器引用集合

    const renderingPages = ref(new Set()); // 正在渲染的页码集合，避免重复渲染
    const currentPages = ref(new Set());   // 当前可见的页码集合
    const textLayers = new Map();
    const renderJobs = new Map();
    const renderTasks = new Map();         // 存储每个页面的渲染任务，用于取消

    const pageWidth = ref(600); // 统一管理页面宽度，所有缩放路径都通过修改它来触发重新渲染

    const pageAspectRatios = ref({});
    const paintedPages = ref(new Set());
    const renderedWidths = new Map();
    let layoutJob = null;

    const SetPageWidth = async (width, pointer) => {
        const reader = readerContainer.value;
        if (!reader || !totalPages.value) {
            pageWidth.value = width;
            return;
        }

        const readerRect = reader.getBoundingClientRect();
        const targetY = pointer?.y ?? readerRect.top + reader.clientTop;
        // In a page gap, anchor to the next page and preserve the gap offset.
        let low = 1;
        let high = totalPages.value;
        while (low < high) {
            const mid = Math.floor((low + high) / 2);
            const rect = pageContainerRefs[mid]?.getBoundingClientRect();
            if (!rect || rect.bottom > targetY) high = mid;
            else low = mid + 1;
        }
        const anchor = pageContainerRefs[low];
        const before = anchor?.getBoundingClientRect();
        const job = layoutJob;
        pageWidth.value = width;
        if (!before) return;

        await nextTick();
        if (job !== layoutJob || reader !== readerContainer.value ||
            pageContainerRefs[low] !== anchor || pageWidth.value !== width) return;

        const after = anchor.getBoundingClientRect();
        const scaleOffset = (offset, oldSize, newSize) => {
            if (!oldSize || offset <= 0) return offset;
            if (offset >= oldSize) return newSize + offset - oldSize;
            return offset * newSize / oldSize;
        };
        const y = scaleOffset(targetY - before.top, before.height, after.height);
        const deltaY = after.top + y - targetY;
        if (pointer) {
            const x = scaleOffset(pointer.x - before.left, before.width, after.width);
            reader.scrollLeft += after.left + x - pointer.x;
        }
        reader.scrollTop += deltaY;
    };

    let pageObserver = null;    // 交叉观察器实例
    let renderTimeout = null;   // 渲染节流定时器

    const RENDER_THROTTLE = 200; // 渲染节流时间（毫秒）

    const textDivsByPage = shallowReactive(new Map());

    const removeTextLayer = (pageNum) => {
        textDivsByPage.delete(pageNum);
        const layer = textLayers.get(pageNum);
        if (!layer) return;
        layer.cancel();
        layer.div.remove();
        textLayers.delete(pageNum);
    };

    const cancelPageRender = (pageNum) => {
        renderJobs.delete(pageNum);
        renderTasks.get(pageNum)?.cancel();
        renderTasks.delete(pageNum);
        renderingPages.value.delete(pageNum);
        removeTextLayer(pageNum);
    };

    /**
     * 注册页面 DOM 引用
     * @param {number} pageNum - 页码
     * @param {Object|null} els - DOM 元素对象或 null（用于清除）
     */
    function RegisterPageRefs(pageNum, els) {
        if (els) {
            pageContainerRefs[pageNum] = els.container;
            pageCanvasRefs[pageNum] = els.canvas;
            pageTextLayerRefs[pageNum] = els.textLayer;
            
        } else {
            cancelPageRender(pageNum);
            paintedPages.value.delete(pageNum);
            renderedWidths.delete(pageNum);
            // 清除引用
            delete pageContainerRefs[pageNum];
            delete pageCanvasRefs[pageNum];
            delete pageTextLayerRefs[pageNum];
        }
    }

    /**
     * 清除文档渲染状态，DOM 引用由组件的挂载和卸载管理
     */
    const ClearPages = async () => { 
        if (renderTimeout) clearTimeout(renderTimeout);
        layoutJob = null;
        pageAspectRatios.value = {};
        paintedPages.value.clear();
        renderedWidths.clear();
        pageObserver?.disconnect();
        for (const pageNum of new Set([...renderJobs.keys(), ...textLayers.keys()])) {
            cancelPageRender(pageNum);
        }
        currentPages.value.clear();
        renderingPages.value.clear();
    };

    /**
     * 计算页面的 viewport 和 outputScale
     * @param {Object} page - PDF 页面对象
     * @returns {Object} 包含 viewport 和 outputScale 的对象
     */
    const computePageViewport = (page) => {
        const naturalViewport = page.getViewport({ scale: 1 });
        const viewport = page.getViewport({ scale: pageWidth.value / naturalViewport.width });
        // 高分辨率渲染（考虑 devicePixelRatio）
        // devicePixelRatio 是一个表示设备像素与CSS像素之间关系的值。对于普通屏幕，这个值通常是1；
        // 对于高DPI屏幕（如Retina显示屏），这个值可能是2或更高。这意味着在高DPI屏幕上，每个CSS像素实际上由多个物理像素组成。
        const outputScale = (window.devicePixelRatio || 1) * 1.2;
        
        return { viewport, outputScale };
    };

    // Resolve geometry before restoring position or starting lazy paint.
    // Bound concurrent PDF.js requests for long documents.
    const InitPageGeometry = async () => {
        const doc = pdfDoc.value;
        if (!doc) return false;
        const job = {};
        layoutJob = job;
        const ratios = {};
        const batchSize = 16;
        for (let start = 1; start <= doc.numPages; start += batchSize) {
            const end = Math.min(start + batchSize, doc.numPages + 1);
            await Promise.all(Array.from({ length: end - start }, async (_, index) => {
                const pageNum = start + index;
                try {
                    const page = await doc.getPage(pageNum);
                    const { width, height } = page.getViewport({ scale: 1 });
                    ratios[pageNum] = height / width;
                } catch (error) {
                    console.warn(`无法读取第 ${pageNum} 页的尺寸`, error);
                }
            }));
            if (job !== layoutJob || doc !== pdfDoc.value) return false;
        }
        pageAspectRatios.value = ratios;
        await nextTick();
        return job === layoutJob && doc === pdfDoc.value;
    };

    /**
     * 渲染单一页面：先算尺寸，再画 canvas，最后再补文本层
     * @param {number} pageNum - 要渲染的页码
     */
    const RenderPage = async (pageNum) => {
        // 检查是否正在渲染或 PDF 文档是否存在
        if (!pdfDoc.value || !pageAspectRatios.value[pageNum] ||
            renderingPages.value.has(pageNum) || renderedWidths.get(pageNum) === pageWidth.value) {
            return;
        }
        
        console.log(`开始渲染第 ${pageNum} 页`);
        // 标记正在渲染的页码，避免重复渲染
        renderedWidths.delete(pageNum);
        renderingPages.value.add(pageNum);
        const job = {};
        renderJobs.set(pageNum, job);
        
        try {
            // 获取 PDF 页面对象
            const page = await pdfDoc.value.getPage(pageNum);
            if (renderJobs.get(pageNum) !== job) return;
            const canvas = pageCanvasRefs[pageNum];
            const textLayer = pageTextLayerRefs[pageNum];
            if (!canvas) {
                console.warn(`第 ${pageNum} 页的 canvas 不存在`);
                return;
            }

            // 计算页面视口和输出缩放比例
            const width = pageWidth.value;
            const { viewport, outputScale } = computePageViewport(page);
            console.log(viewport);
            // Set the bitmap resolution. CSS keeps the canvas fitted to the page box.
            canvas.width = Math.floor(viewport.width * outputScale);
            canvas.height = Math.floor(viewport.height * outputScale);

            // context.setTransform()方法用于设置当前的变换矩阵。通过将outputScale应用于x和y轴，我们确保了在高DPI屏幕上渲染的内容被正确缩放，从而保持清晰度。
            const context = canvas.getContext('2d');
            
            // ⚠️ 关键修复：在设置新的 transform 之前，先重置为默认状态
            // 避免多次渲染时 transform 累积导致的问题（如文字倒置）
            context.setTransform(1, 0, 0, 1, 0, 0);
            
            // context.setTransform()的函数原型是：context.setTransform(a, b, c, d, e, f)，其中a、b、c、d、e、f分别对应变换矩阵的元素。通过将outputScale应用于a和d，我们实现了在x和y轴上的缩放。
            // 即，canvas.width和canvas.height调整了画布大小，而context.setTransform()确保了绘制的内容按照正确的比例缩放，从而在高DPI屏幕上保持清晰。
            context.setTransform(outputScale, 0, 0, outputScale, 0, 0);
            
            // 渲染页面，renderContext包含了canvas的2D渲染上下文和页面的viewport信息，pdf.js会根据这些信息将PDF页面渲染到canvas上。
            const renderContext = {
            canvasContext: context,
            viewport: viewport,
            }; 

            console.log('开始渲染页面内容');
            // 执行页面渲染并等待完成，保存任务引用以便后续取消
            const renderTask = page.render(renderContext);
            renderTasks.set(pageNum, renderTask); // 存储渲染任务
            await renderTask.promise;
            if (renderJobs.get(pageNum) !== job) return;
            renderTasks.delete(pageNum); // 渲染完成后清除任务引用

            paintedPages.value.add(pageNum);

            if (textLayer) {
                removeTextLayer(pageNum);
                let textDivs;
                const layer = new TextLayerBuilder({
                    highlighter: {
                        setTextMapping: divs => { textDivs = divs; },
                        enable() {},
                        disable() {},
                    },
                    pdfPage: page,
                    onAppend: (div) => {
                        if (renderJobs.get(pageNum) === job) textLayer.append(div);
                    },
                });
                layer.div.style.setProperty('--total-scale-factor', viewport.scale * viewport.userUnit);
                textLayers.set(pageNum, layer);
                await layer.render({ viewport });
                if (renderJobs.get(pageNum) !== job) layer.cancel();
                else if (textDivs) textDivsByPage.set(pageNum, textDivs);
            }

            if (renderJobs.get(pageNum) === job) renderedWidths.set(pageNum, width);
            console.log(`第 ${pageNum} 页渲染完成`);
        } catch (err) {
            // 如果是取消操作导致的错误，静默处理
            if (renderJobs.get(pageNum) === job && err.name !== 'RenderingCancelledException') {
                console.error(`渲染第 ${pageNum} 页失败:`, err);
            }
        } finally {
            if (renderJobs.get(pageNum) === job) {
                renderJobs.delete(pageNum);
                renderingPages.value.delete(pageNum);
                renderTasks.delete(pageNum);
            }
        }
    };

    // 设置交叉观察器：只负责“哪些页进入可视范围后要开始渲染”，不负责决定当前页码
    const SetupIntersectionObserver = () => {
        if (pageObserver) {
            pageObserver.disconnect();
        }

        pageObserver = new IntersectionObserver((entries) => {
            entries.forEach(entry => {
                const pageNum = Number(entry.target.dataset.pageNum);
                if (entry.isIntersecting) {
                    currentPages.value.add(pageNum);
                    RenderPage(pageNum);
                } else {
                    currentPages.value.delete(pageNum);
                }
            });
            console.log('当前可见页码:', Array.from(currentPages.value));
        }, {
            root: readerContainer.value,
            rootMargin: '200px' // 提前200px开始加载
        });
        
        const pageContainers = pdfCanvas.value?.querySelectorAll('.pdf-page-container');
        pageContainers?.forEach(container => pageObserver.observe(container));
    };

    const RerenderVisiblePages = () => {
        if (renderTimeout) clearTimeout(renderTimeout);

        renderTimeout = setTimeout(() => {
            currentPages.value.forEach(pageNum => {
                if (renderedWidths.get(pageNum) === pageWidth.value) return;
                cancelPageRender(pageNum);
                RenderPage(pageNum);
            });
        }, RENDER_THROTTLE);
    };

    onBeforeUnmount(ClearPages);

    return {
        RegisterPageRefs,
        ClearPages,
        InitPageGeometry,
        pageAspectRatios,
        paintedPages,
        SetupIntersectionObserver,
        RerenderVisiblePages,
        pageCanvasRefs,
        pageTextLayerRefs,
        textDivsByPage,
        pageContainerRefs,
        renderingPages,
        currentPages,
        pageWidth,
        SetPageWidth,
    };
    
}
