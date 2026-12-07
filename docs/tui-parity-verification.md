# TUI 功能对齐验收

当前 TUI 为 `go/internal/cli` 中的 Bubble Tea 实现。功能对齐以 Go 行为测试为主，桌面端通过共享 `app.Runtime` 与会话服务保持一致。本页记录可重复执行的验证入口和覆盖范围。

## 验证命令

```bash
cd go
go test ./internal/cli ./internal/app ./internal/server
```

```bash
cd desktop
npm test          # Vitest
npm run test:e2e  # Playwright
```

TUI 本身不依赖桌面端构建；桌面端测试用于确认共享运行时与接口没有回归。

## 覆盖范围

| 范围 | 行为 | 主要测试 |
| --- | --- | --- |
| 布局 | 120×30 宽屏、80×24 单栏、欢迎区、帮助与确认弹窗 | `TestTUIPreviewLayout`、`TestTUINarrowLayout`、`TestTUIWelcomeLayout`、`TestTUIHelpAndConfirmLayout` |
| 滚动与命令候选 | PgUp/PgDn 与 Home/End 滚动、`/` 前缀候选 | `TestTUICommandSuggestionsAndScroll`、`TestTUIHelpToggleAndScrollKeys` |
| 渲染 | 助手 Markdown 代码块、宽字符宽度、基础视图 | `TestTUIAssistantMarkdownCodeBlock`、`TestDisplayWidthHelpers`、`TestBubbleViewRenders` |
| 逐行模式 | 帮助命令列表、未配置 LLM 的提示 | `TestTUIHelpListsCommands`、`TestLineTUIReportsUnconfiguredLLM` |
| CLI 入口 | 默认配置视图、写入配置、初始化流程 | `TestConfigCommandDefaultView`、`TestConfigSetValidKey`、`TestInitCommandWritesConfig` |
| 会话 | 列表、数量限制、跨工作区恢复拒绝 | `TestSessionsCommandWithSessions`、`TestSessionsCommandWithLimit`、`TestSessionsRestoreRejectsOtherWorkspace` |
| 服务端 | `serve` 默认 host/port 与鉴权开关 | `TestServeDefaultFlags` |
| 知识库 | 文件/目录导入、检索、结构过滤、持久化 | `TestKBAddFile`、`TestKBAddDirectory`、`TestKBSearchOutputsRankedResults`、`TestKBPersistReplacesPreviousVersions` |
| 日志与统计 | Trace 读取、列表、Span 树、统计与审计 | `TestLogsListSingleTrace`、`TestLogsViewParentChildSpans`、`TestStatsWithData`、`TestAuditEmpty` |
| 记忆与技能 | 记忆列表/清空、技能创建/校验/默认值 | `TestMemoryListWithData`、`TestMemoryClear`、`TestSkillInitCreatesSkillFile`、`TestSkillUsePersistsDefault` |
| 评估 | 统计、基准运行、报告相关性、公共辅助函数 | `TestEvalStatsCommandPort`、`TestEvalBenchmarkRunReportPort`、`TestEvalStatsCorrelationPort`、`TestEvalCommonHelpersPort` |

## 尚未自动化的部分

- 实际终端的前景色、背景色与主题响应需要人工查看；单元测试只验证 `AdaptiveColor` 与视图内容。
- 输入法、宿主终端对 `Ctrl` 组合键的截获、真实鼠标行为不做自动断言。
- 110 列以上信息栏的具体内容由渲染逻辑保证，现有布局测试覆盖宽屏视图，但不逐项断言侧栏文本。
- 真实模型调用与外部 MCP 服务不在回归范围内；测试使用本地替身或已存数据。

## 行为基线

- 交互终端使用 Bubble Tea 备用屏幕；stdin 非终端时自动退回逐行模式。
- 运行中的任务由 `Ctrl+C`/`Ctrl+Q` 先取消，再退出。
- 工具确认只接受 `y` 批准、`n` 或 `Esc` 拒绝；没有全局跳过确认的开关。
- 宽度低于 110 列时不显示右侧信息栏。