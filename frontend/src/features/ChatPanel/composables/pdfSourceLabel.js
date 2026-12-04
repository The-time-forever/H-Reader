export function pdfSourceLabel(source) {
  const range = source.sourceType === 'search' ? '搜索命中' : {
    full: '整页', left: '左半页', right: '右半页', top: '上半页', bottom: '下半页',
  }[source.part];
  return `第 ${source.page} 页${range ? `·${range}` : ''}`;
}
