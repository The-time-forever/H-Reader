# H-Reader 开发指引

H-Reader 是基于 Go、Wails v3、Vue 3 和 PDF.js 的本地 PDF 阅读器。产品行为与开发环境见 [README](README.md)，模块职责、数据流与本地路径见 [项目结构](PROJECT_STRUCTURE.md)。

## 按任务定位

| 任务 | 先看 |
| --- | --- |
| 书架、Zotero、打开书籍 | [Bookshelf](frontend/src/features/Bookshelf/) 和 [书籍服务](services/book/) |
| PDF 渲染、选文、搜索、标注或截图 | [Reader](frontend/src/features/Reader/)。跨书架、阅读器和侧栏的导航从 [App.vue](frontend/src/App.vue) 查起 |
| 右侧栏、原地问、模型配置或会话恢复 | [ChatPanel](frontend/src/features/ChatPanel/)、Reader 的 [useInlineAsk.js](frontend/src/features/Reader/composables/useInlineAsk.js)、[聊天服务](services/chat/) 和 [配置服务](services/config/) |
| 模型请求、上下文预算或工具调用 | [llmkit](llmkit/)。涉及模型查阅 PDF 时，沿 [pdf_tools.go](services/chat/pdf_tools.go) 和 [pdfToolEvents.js](frontend/src/features/Reader/composables/pdfToolEvents.js) 核对两端 |
| 桌面打包或发布附件 | [打包指南](PACKAGING.md) 和 [构建任务](Taskfile.yml) |

## 跨模块约定

- Wails 服务在 [main.go](main.go) 注册。修改暴露给前端的 Go 方法或传输类型时，用 [构建任务](build/Taskfile.yml) 重新生成 `frontend/bindings/`，并检查调用方和生成差异。
- PDF 页码从 1 开始。截图工具接受 PDF 坐标或显示页百分比，返回的来源位置统一为显示页百分比。页内标记使用 0–1 的归一化坐标。改坐标时，核对生成、存储与跳转各处的转换。
- 以 PDF 内容哈希作为书籍身份，保留文件移动后的阅读记录和会话关联。改存储时用已有数据验证读取。改会话删除或编辑时，核对关联的大头针。改原地问删除时，核对关联笔记是否保留、问答入口是否解除关联。

## 验证

- 按改动范围运行 [前端和 Go 回归测试](PROJECT_STRUCTURE.md#回归测试与构建)。完整 Go 测试依赖 `frontend/dist/`，因为 `main.go` 会嵌入前端产物。涉及模型请求时，沿用 Go 测试里的本地模拟接口和合成凭据。
- 仅在修改前端时使用 Codex 内置浏览器做开发预览。优先使用实际项目组件和热更新，需要 Wails 接口时可用合成数据和模拟接口。
- 界面由人从目标平台的桌面应用手动验收，Windows 使用 `bin/hreader.exe`。准备好可直接打开的应用，列出操作与预期结果，尽量少用 Computer Use。
- 涉及安装包、原生剪贴板或配置迁移时，按 [桌面验证](PROJECT_STRUCTURE.md#桌面验证) 准备受影响平台的验证环境。交付时写明已执行的构建和自动测试，以及人工验收状态。

## 本地构建产物

- 按验收需要构建桌面应用。Windows 本地重建统一输出到 `bin/hreader.exe`，沿用标准构建任务。启动、导览、Zotero 等场景共用这一个 EXE，必要时用独立的测试数据切换状态。
- 临时诊断程序输出到 `.task/`，用完清理。构建产物不提交 Git。发布产物按 [打包指南](PACKAGING.md) 保存在 `bin/releases/`。

## Agent skills

### Issue tracker

开发工单使用 `The-time-forever/H-Reader` 的 GitHub Issues。见 [工单跟踪](docs/agents/issue-tracker.md)。

### Triage labels

分诊使用五个默认标签。见 [分诊标签](docs/agents/triage-labels.md)。

### Domain docs

采用单一领域上下文，使用根目录的 `GLOSSARY.md` 和 `docs/adr/`。见 [领域文档](docs/agents/domain.md)。
