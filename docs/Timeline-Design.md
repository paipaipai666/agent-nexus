# 执行时间线与工具调用的设计依据

## 用户要完成的判断

聊天时，用户需要知道代理在做什么、是否需要介入。复盘时，用户需要定位某次调用、判断时间消耗、核实模型收到的上下文。两个入口共享动作词和状态，展开层级取决于当前任务。

## 参考与取舍

| 一手资料 | 观察 | 在 AgentNexus 中的应用 |
| --- | --- | --- |
| [Grafana · Traces in Explore](https://grafana.com/docs/grafana/latest/visualizations/explore/trace-integration/) | 以父子跨度、时间条和可展开的明细呈现一次请求。 | 对齐动作、耗时与调用关系。工具与技能归到发起步骤，点击查看数据。 |
| [Langfuse · Trace Timeline View](https://langfuse.com/changelog/2024-06-12-timeline-view) | 时间图帮助辨认代理多步执行中的耗时和并行行为。 | 用统一刻度比较模型调用。当前日志只有单次模型耗时可稳定比较，因此横轴明确为累计模型时间。并发工具耗时单列。 |
| [VS Code · Use tools with agents](https://code.visualstudio.com/docs/agents/run/tools) | 对话中的调用支持分组，展开可以检查输入与输出。 | 单次操作直接呈现，多次完成的操作按类型汇总。执行中和失败状态在收起时也可见。 |
| [Nielsen Norman Group · Progressive Disclosure](https://www.nngroup.com/articles/progressive-disclosure/) | 先展示最重要的选项，为低频细节提供清晰入口。 | 错误原因和对应步骤靠近，命令全文、参数、原始事件与模型消息按需读取。 |
| [W3C · Disclosure Pattern](https://www.w3.org/WAI/ARIA/apg/patterns/disclosure/) | 展开控件使用按钮、展开状态和键盘激活。 | 用原生按钮与 `aria-expanded`，保留焦点提示和减少动效。 |

## 评审标准

- 三步调研遇到四次失败时，首屏能找到失败原因，一次点击即可检查首个失败调用。
- 成批读取文件时，收起后仍能看出操作类型与数量。执行中手动展开的结果在完成后保持展开。
- 缺少耗时的历史记录使用已记录的输出字符或时间戳。禁止用流式片段数推算 Token、用累计调用耗时冒充任务墙钟时间。
- 检查明暗主题、窄屏、长路径、空输出、键盘操作与缺失快照。仅使用脱敏测试数据制作截图。
