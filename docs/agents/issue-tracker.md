# 工单跟踪

个人开发待办、实验和实现拆分记录在 `The-time-forever/H-Reader` 的 GitHub Issues。向上游报告问题或提出功能建议时，另按上游的贡献流程处理。

## 工单操作

- 用 `gh issue create`、`gh issue view` 和 `gh issue list` 创建、读取和查询工单。所有 `gh issue` 和 `gh label` 命令均加 `--repo The-time-forever/H-Reader`。多行正文用 `--body-file`。
- 查询和读取工单时，按需读取编号、标题、正文、标签和评论，并使用 `--label` 和 `--state` 筛选。
- 用 `gh issue comment` 留下进展或关闭原因，用 `gh issue edit --add-label` 或 `--remove-label` 更新标签，再按需执行 `gh issue close`。
- `gh api` 请求使用完整路径 `repos/The-time-forever/H-Reader/...`。建立子工单时，向 `issues/<parent>/sub_issues` 提交子工单的数据库 ID。建立依赖时，向 `issues/<child>/dependencies/blocked_by` 提交阻塞工单的数据库 ID。用 `gh api repos/The-time-forever/H-Reader/issues/<n> --jq .id` 查询数据库 ID。接口不可用时，在正文记录 `Part of #<parent>` 或 `Blocked by: #<n>`。所有阻塞工单关闭后即可开始。
- 技能要求发布工单时，在 fork 创建 Issue。要求加载工单时，从 fork 读取对应编号。

## Pull requests as a triage surface

**PRs as a request surface: no.**

## Wayfinder

- 用 `wayfinder:map` 标记汇总工单，在正文维护笔记、已有决定和待澄清事项。
- 子工单使用 `wayfinder:research`、`wayfinder:prototype`、`wayfinder:grilling` 或 `wayfinder:task`。优先使用原生子工单关联，也可在汇总工单正文维护任务列表。
- 按汇总工单顺序选取第一个开放、无人认领且无未关闭依赖的子工单。用 `gh issue edit <n> --add-assignee @me` 认领。
- 完成后留言说明结果、关闭子工单，并把结论摘要和链接补到汇总工单。
