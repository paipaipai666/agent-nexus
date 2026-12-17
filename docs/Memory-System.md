> **[中文](Memory-System.md) | [English](Memory-System.en.md)**

# 🧠 记忆系统

## 跨会话偏好

在桌面端打开「记忆 → 偏好 → 添加偏好」，选择个人全局或项目私有，填写一个稳定的键和一句话。比如把 `reply.language` 设为「默认用中文回答」。个人全局在同一数据目录下生效。项目私有只适用于当前工作区，另一个 worktree 有独立的设置。同键时项目私有优先，本次明确要求优先于两者。

也可以在工作区根目录运行以下命令。创建时省略版本，修改和撤销时使用 `list` 第三列的最新版本。如果版本失效，先重新查看当前内容。

```bash
nexus memory preferences set user reply.language "默认用中文回答"
nexus memory preferences set workspace reply.language "本项目默认用英语回答"
nexus memory preferences list
nexus memory preferences set workspace reply.language "本项目默认用法语回答" REVISION
nexus memory preferences remove workspace reply.language NEW_REVISION
```

- **已记录**的旧笔记、后台提取结果和压缩转存内容保留在 `memory.db`。它们不会自动成为偏好。
- **待确认**的偏好可由 `memory_save` 提出，使用 `category=preference`、`scope=user` 或 `scope=workspace` 和稳定的 `key`。在「偏好」页核对范围、内容和被替换的值后确认或拒绝。共享项目提案批准后会写入可能提交到仓库的 `.agentnexus/` 文件。工作日志单独写入本地 `worklog/`。
- **已生效**的偏好来自手动设置或确认。每个范围最多 6 条，每条单行不超过 128 个 UTF-8 字节，约 42 个常用汉字。键以小写字母开头，允许小写字母、数字、点、短横线和下划线，最长 40 位。
- **上轮已提供给模型**表示该版本进入上轮请求上下文。开启读取后，这些文字会随普通请求发给配置的模型。不要保存凭据或秘密。时间线快照将独立的私人偏好消息替换为长度提示，原始对话、工具结果和模型复述仍可能包含相关内容。

在「偏好」页或交互终端中通过 `/memory read off` 和 `/memory write off` 分别暂停当前会话的自动读取和写入。用 `on` 恢复。开关只保存在当前运行实例，不影响手动管理和正常对话保存。撤销从下一轮开始生效，删除来源笔记也会撤销相应偏好。`nexus memory clear` 会清除所有工作区的长期记录、偏好和提案，保留对话和项目文件。

## 每轮读取

主代理每轮从 `active_preferences` 查询一次全局和本工作区的偏好，查询上下文限时 20 ms。随后读取 `MEMORY.md` 尾部最多 32 KiB 和 `state.md` 开头最多 8 KiB，优先选择最新决策。自动记忆合计最多 4 KiB，按本地估算最多 1,024 tokens。超限会跳过完整条目，来源不可用时继续使用其他来源。工具步骤复用本轮结果，子代理不自动继承私人偏好。读取过程不额外请求模型。

`history_search` 仅在当前会话最近 100 条可见消息中按关键词查找，每条检查前 2,000 字，不读取已撤销的消息或其他工作区归档。

## 回合完成与后台提取

主代理生成最终答案后提交长期记忆提取，运行时另外保存对话。`ConcludeAsync(question, answer, allowMemory)` 返回 `*ExtractionFuture`，聊天路径不等待；测试或批处理可调用 `Wait()`。同一会话的提取由单 worker 按提交顺序串行执行；`Close()` 会取消排队任务并阻止晚到结果写入。提取属于可选的进程内工作，关闭或崩溃可能丢弃尚未提取的内容，聊天结果已独立保存。

## STM 压缩金字塔

`MaybeCompact()` 从低到高逐层触发：

| 层 | 触发条件 | 操作 |
|----|----------|------|
| 1 断路器 | 连续 3 次压缩失败 | 跳过压缩并退避 (30s → 120s)；半开探测恢复 |
| 2 Snip | STM 超过 14 条 | 保留最近 10 条 |
| 3 时间微压缩 | 距上次 API 调用 > `time_microcompact_interval` (默认 300s) | 清除可恢复工具结果 |
| 3b 消息微压缩 | 紧接 LLM 分段摘要前 | 清除旧可恢复工具结果（保留最近 5 条） |
| 4 读时投影 | token 占用 ≥ 90% ctx | 见下方「读时投影」章节 |
| 5 分段索引 | token 达到压缩阈值 | 写 transcript → LTM drain 高重要性消息 → LLM 分段摘要替换旧消息 |

**断路器状态机**：`closed → open (退避) → half-open (探测) → closed/open`

**LTM Drain**：分段摘要前将 importance ≥ 0.7 且内容不少于 20 字符的非工具消息写入 LTM（截断 2000 字符），确保关键信息不丢失。

**可恢复工具**：`file_read`、`file_list`、`file_write`、`grep_search`、`shell_exec`、`web_search`、`web_fetch`、`history_search`。压缩后可按 `post_compact_max_files` / `post_compact_token_per_file` 恢复最近读取的文件。

## 读时投影（projection.go）

非破坏性读时压缩，在每次 LLM 调用前按 token 占比自动选择策略：

| 占比 | 策略 | 操作 |
|------|------|------|
| < 90% | 无 | 不做处理 |
| 90%-95% | `ProjectMild` | 助手/工具消息 > 1000 字符截断（前 500 + 后 500），保留最近 4 条不截断 |
| ≥ 95% | `ProjectAggressive` | 清除可恢复工具结果，助手消息截断，插入 `[上下文投影]` 分隔标记 |

**重要性保护**：importance ≥ 0.7 的消息免于截断。

## LTM 写入与驱逐

**写入行为**：
- 同一会话已有相同内容和类别的有效记录时，importance 提升 0.05（上限 1.0），刷新 `last_accessed_at`（不修改 `created_at`）
- `MarkSuperseded()` 幂等：`WHERE superseded_by IS NULL`，已被替代的记忆不会被覆盖

**驱逐策略**（超出 `max_memories`）：
1. `compactLowScoreLocked()` — 合并同一会话、同一类别的低分非偏好条目（importance 0.3-0.6，>5 条时把较早的合并为一条 `[合并记忆]`）
2. 按 `(importance + 0.1 × min(2, log(1+access_count))) × 0.6 + decay × 0.4 ASC` 删除超出部分
3. 清理 TTL 过期条目（note 默认 90 天；fact/preference 永不过期）

**重要性类别**（3 类体系）：

| 类别 | 默认权重 | 说明 |
|------|----------|------|
| `fact` | 0.85 | 事实：实体事实 + 结论（永久，高重要性） |
| `preference` | 0.9 | 偏好：用户偏好 + 工具偏好（永久，高重要性） |
| `note` | 0.7 | 笔记：任务进展 + 错误模式 + 对话上下文（临时，中重要性） |

> **迁移映射**：`entity_fact`/`conclusion` → `fact`，`user_preference`/`tool_preference` → `preference`，`task_progress`/`error_pattern`/`conversation` → `note`

记忆工具 `memory_save` 允许调用方显式传入 importance（0.0-1.0）；自动提取使用类别默认值。

## 对话版本控制

`store.VersionManager`（`go/internal/store/version.go`）实现线性检查点系统：

- 每次用户轮次结束时 `Commit()` / `CommitWithWatermark()`，记录 question/answer/消息数
- SQLite 三表：`conversation_checkpoints`（线性链）、`conversation_sessions`（工作区会话 + head 指针）、`conversation_messages`（消息日志）
- 工作区会话管理：`NewVersionManager(store, sessionID, workspace, profile)` 关联会话与工作区
- 消息日志：`AppendMessage(role, content)` 记录完整对话历史
- 支持 undo/redo（`conversation_redo` 在新 commit 后清空）

## 大结果卸载（manager.go）

当工具结果超过 `large_result_threshold`（默认 10240 字节）时，将完整内容写入 `<data-root>/offload/` 并返回短存根：
```
[工具结果已缓存] 文件: /path/to/offload/{session_id}_{timestamp}.txt
预览(前500字符): {preview}
```
- 自动清理：每次卸载时删除超过 24 小时的旧文件
- 由 `MemoryManager.Append()` 在追加 STM 前触发；`offload_enabled=false` 可关闭

## 手动反思（app/reflection.go）

`nexus memory reflect` 只处理当前工作区的近期笔记。默认回看 7 天、最多 50 条，上限 200 条。至少有 5 条才调用模型。每条结论必须引用实际提供给模型的笔记 ID，批准前再次验证来源。批准后写入共享项目文件，保留原笔记。

## 项目记忆（project.go）

工作区下 `.agentnexus/` 保存长期项目知识：

| 文件 | 用途 |
|------|------|
| `MEMORY.md` | 索引（一行一条，最多 200 行） |
| `memo.md` | 不可猜的命令、约定、landmines |
| `decisions.md` | 决策 + 理由 + 被否方案 |
| `lessons.md` | 踩坑记录（带 #tag） |
| `state.md` | 当前状态 |
| `worklog/` | 按日期的工作日志，自动轮转 |
| `archive/` | 归档 |

`nexus memory project` 显示当前工作区的索引与状态。

## 监控与运维

`StatsDetailed()` 输出 `total`、`by_category`、`never_accessed`、`never_accessed_rate`、`superseded`、`pending`。CLI：

```bash
nexus memory list
nexus memory stats
nexus memory pending
nexus memory approve <id>
nexus memory reject <id>
nexus memory reflect --days 7 --max-memories 50
nexus eval memory
```

`nexus eval memory` 直接打印同一份 `StatsDetailed()` 指标。
