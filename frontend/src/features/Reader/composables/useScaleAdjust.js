import { onMounted, onBeforeUnmount } from "vue";

/**
 * useScaleAdjust - 页面缩放管理 Composable
 * 
 * 负责处理 PDF 页面的缩放功能，包括：
 * - 放大/缩小控制
 * - 适应宽度
 * - 滚轮缩放
 * - 窗口大小调整
 */
export function useScaleAdjust(
    RerenderVisiblePages, // 重新渲染可见页面的函数
    readerContainer,      // 阅读器容器元素
    pageWidth,            // 页面宽度响应式变量
    SetPageWidth,         // 更新布局并保持缩放锚点
) {
    const MIN_PAGE_WIDTH = 200;   // 最小页面宽度（像素）
    const MAX_PAGE_WIDTH = 4800;  // 最大页面宽度（像素）
    const ZOOM_STEP = 1.1;        // 缩放步长（10%）

    let resizeTimeout = null;  // 窗口调整节流定时器
    let wheelTimeout = null;   // 滚轮事件节流定时器

    let centerTimeout = null;
    let lastPointer = null;
    let gestureStartWidth = null;

    const resizePages = (nextWidth, pointer) => {
        const clamped = Math.min(Math.max(nextWidth, MIN_PAGE_WIDTH), MAX_PAGE_WIDTH);
        if (clamped === pageWidth.value) return;
        clearTimeout(centerTimeout);
        SetPageWidth(clamped, pointer);
        RerenderVisiblePages();
        if (!pointer && nextWidth <= readerContainer.value?.clientWidth) {
            centerTimeout = setTimeout(scrollToCenter, 100);
        }
    };

    const ZoomIn = () => resizePages(pageWidth.value * ZOOM_STEP);
    const ZoomOut = () => resizePages(pageWidth.value / ZOOM_STEP);

    const scrollToCenter = () => {
        if (readerContainer.value) {
            const container = readerContainer.value;
            const scrollWidth = container.scrollWidth;
            const clientWidth = container.clientWidth;
            
            // 只有当内容宽度大于容器宽度时才需要滚动
            if (scrollWidth > clientWidth) {
                // 计算居中位置：(总滚动宽度 - 可视宽度) / 2
                const centerScrollLeft = (scrollWidth - clientWidth) / 2;
                container.scrollLeft = centerScrollLeft;
            }
        }
    };
    
    /**
     * 根据窗口大小自适应画布宽度
     */
    const FitWidth = () => {
        if (!readerContainer.value) return;
        console.log("FitWidth");
        // fitWidth 只负责把"页面宽度"贴合当前阅读器容器，页面高度仍由每页 viewport 动态计算。
        const containerWidth = readerContainer.value.clientWidth - 40;
        console.log("containerWidth", containerWidth);
        resizePages(containerWidth);
    };

    /**
     * 处理 Ctrl+滚轮缩放
     * @param {WheelEvent} event - 滚轮事件对象
     */
    const HandleWheel = (event) => {
        if (!event.ctrlKey && !event.metaKey) return;
        event.preventDefault();
        if (gestureStartWidth !== null || wheelTimeout || !event.deltaY) return;

        wheelTimeout = setTimeout(() => {
            wheelTimeout = null;
        }, 100);

        const step = event.deltaY < 0 ? ZOOM_STEP : 1 / ZOOM_STEP;
        resizePages(pageWidth.value * step, { x: event.clientX, y: event.clientY });
    };

    const rememberPointer = (event) => {
        lastPointer = { x: event.clientX, y: event.clientY };
    };

    const handleGestureStart = (event) => {
        event.preventDefault();
        clearTimeout(centerTimeout);
        gestureStartWidth = pageWidth.value;
    };

    const handleGestureChange = (event) => {
        if (gestureStartWidth === null) return;
        event.preventDefault();
        if (!Number.isFinite(event.scale) || event.scale <= 0) return;

        const rect = reader.getBoundingClientRect();
        const inReader = (point) => point && point.x >= rect.left && point.x < rect.right &&
            point.y >= rect.top && point.y < rect.bottom;
        const gesturePoint = { x: event.clientX, y: event.clientY };
        const center = { x: (rect.left + rect.right) / 2, y: (rect.top + rect.bottom) / 2 };
        const pointer = inReader(gesturePoint) ? gesturePoint : lastPointer;
        resizePages(gestureStartWidth * event.scale, inReader(pointer) ? pointer : center);
    };

    const handleGestureEnd = (event) => {
        event.preventDefault();
        gestureStartWidth = null;
    };

    /**
     * 处理窗口大小改变
     */
    const HandleResize = () => {
        if (resizeTimeout) clearTimeout(resizeTimeout);
        
        // 使用节流避免频繁调整
        resizeTimeout = setTimeout(() => {
            //if (props.pdfSource && pdfDoc.value) {
                FitWidth();
            //}
        }, 200);
    };

    const readerListeners = {
        wheel: HandleWheel,
        pointerenter: rememberPointer,
        pointermove: rememberPointer,
        gesturestart: handleGestureStart,
        gesturechange: handleGestureChange,
        gestureend: handleGestureEnd,
    };
    let reader;
    onMounted(() => {
        window.addEventListener('resize', HandleResize);
        reader = readerContainer.value;
        for (const [name, listener] of Object.entries(readerListeners)) {
            reader?.addEventListener(name, listener, { passive: false });
        }
    });

    onBeforeUnmount(() => {
        window.removeEventListener('resize', HandleResize);
        for (const [name, listener] of Object.entries(readerListeners)) {
            reader?.removeEventListener(name, listener);
        }
        clearTimeout(resizeTimeout);
        clearTimeout(wheelTimeout);
        clearTimeout(centerTimeout);
    });

    return {
        ZoomIn,
        ZoomOut,
        FitWidth,
        HandleWheel,
        HandleResize,
    }
};