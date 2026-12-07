> **[中文](Home.md) | [English](Home.en.md)**

# 🏠 AgentNexus

**ReAct 单智能体任务协同 CLI** — 持久化数据留在本机，生产就绪。

[![License](https://img.shields.io/badge/License-MIT-green)](https://github.com/agentnexus/agentnexus/blob/main/LICENSE)

AgentNexus 将 LLM 的推理能力与 21 种内置工具结合，通过 FSM 驱动的安全循环完成复杂任务。向量库、记忆和追踪日志保存在本机；模型请求只发送到你配置的提供商。

```mermaid
graph TD
    User["用户 (CLI/TUI/Desktop)"] --> CLI["CLI 层 (Cobra + Bubble Tea)"]
    CLI --> ReAct["ReAct Agent (FSM 6 状态 × 14 规则)<br>三级 LLM 策略降级"]
    ReAct --> Gate["tools.Registry 治理网关<br>①RBAC②启用③Schema④限流⑤HITL⑥超时⑦审计"]
    Gate --> Tools["工具执行层<br>21 个内置工具 + MCP 扩展"]
    Tools --> Local["本地基础设施<br>Go 向量 | SQLite 关系 | JSONL 追踪"]
```

## 核心能力

| 能力 | 一句话描述 |
|------|-----------|
| **对话与任务** | TUI 交互界面，ReAct 循环自动规划→执行→观察 |
| **本地记忆** | STM 压缩金字塔 + LTM 双存储（嵌入+结构），评分驱逐 |
| **知识库 RAG** | 稠密+稀疏+RRF+重排序混合检索，支持 PDF/DOCX/XLSX/HTML/JSON 与文本/源码 |
| **浏览器自动化** | 通过外部 MCP 服务器接入浏览器工具（如 Playwright/CDP） |
| **安全沙箱** | bubblewrap/Seatbelt/Low-IL → Docker → 本地兜底 |
| **工具审计** | 7 道安全关卡，每步可追溯 |
| **可观测性** | Trace 树 + Token 成本 + 审计日志 |
| **评估体系** | 9 个评估器，CI 模式门控 |
| **Skill 工作流** | 可复用模板，词项匹配自动路由 |
| **MCP 集成** | 外部工具全治理接入 |
| **子代理** | Agent-in-Agent 隔离委派 |
| **Wiki 知识系统** | 混合 Wiki + RAG，置信度路由、校准、传播、审查队列 |

## 快速链接

- [🚀 快速开始](Getting-Started.md)
- [⌨ 命令速查](Commands.md)
- [⚙ 配置参考](Configuration.md)
- [🏗 完整架构](Architecture.md)
