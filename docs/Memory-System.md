> **[中文](Memory-System.md) | [English](Memory-System.en.md)**

# 🧠 记忆系统

## 双层架构

```
用户交互 → MemoryManager (贯穿 Agent 生命周期)
    │
    ├── init_session(question)
    │     ├── 项目记忆 → 读取 .agentnexus/MEMORY.md 与 state.md
    │     ├── 短期摘要 + 问题编码 → SQLite LTM 搜索 (top-5, min_similarity=0.5)
    │     ├── 格式化 → 注入系统提示 {memory_context}
    │     └── 记录写游标
    │
    ├── append(role, content) — 每次 Agent 消息
    │     ├── 工具结果 > large_result_threshold → 卸载到磁盘，返回短存根 + 预览
    │     └── 追加到 STM（超过 max_messages 时丢弃最旧一条）
    │
    ├── refresh_ltm_context()
    │
    ├── conclude(question, answer, allow_memory)
    │     ├── 两级预过滤
    │     │     ├── 第一级：规则过滤（0ms）— 强信号快速通过、明显无信息快速拒绝
    │     │     └── 第二级：LLM 门控（边界情况，可关闭）
    │     ├── LLM 提取 → fact / preference / note 三类
    │     ├── PII 脱敏（internal/pii 正则：邮箱、手机号、API key、银行卡）
    │     ├── 语义去重（与已有记忆 cosine ≥ 0.90 → 跳过）
    │     └── 写入 LTM（SQLite + 向量 BLOB）
    │
    └── run_reflection() — 周期性整理
          ├── 拉取近期 note 类记忆 (≥ 5 条)
          ├── LLM 归纳高阶模式 → 写入 pending_memories 待确认队列
          └── 人工 approve 后才进入 LTM 或项目记忆
```

长期记忆使用 SQLite。`LongTerm` 直接读写 `memory.db` 的 `long_term_memories` 表，向量以 `[]float32` 小端 BLOB 存放在 `memory_embeddings` 表；检索在 Go 进程内计算余弦相似度。

## 回合完成与后台提取

Agent 在最终答案通过停止检查并完成本轮保存后确认任务完成，再提交长期记忆提取。`ConcludeAsync(question, answer, allowMemory)` 返回 `*ExtractionFuture`，聊天路径不等待；测试或批处理可调用 `Wait()`。同一会话的提取由单 worker 按提交顺序串行执行；`Close()` 会取消排队任务并阻止晚到结果写入。提取属于可选的进程内工作，关闭或崩溃可能丢弃尚未提取的内容，聊天结果已独立保存。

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

**可恢复工具**：`file_read`、`file_list`、`file_write`、`grep_search`、`shell_exec`、`web_search`、`web_fetch`、`kb_search`、`history_search`、`memory_search`。压缩后可按 `post_compact_max_files` / `post_compact_token_per_file` 恢复最近读取的文件。

## 读时投影（projection.go）

非破坏性读时压缩，在每次 LLM 调用前按 token 占比自动选择策略：

| 占比 | 策略 | 操作 |
|------|------|------|
| < 90% | 无 | 不做处理 |
| 90%-95% | `ProjectMild` | 助手/工具消息 > 1000 字符截断（前 500 + 后 500），保留最近 4 条不截断 |
| ≥ 95% | `ProjectAggressive` | 清除可恢复工具结果，助手消息截断，插入 `[上下文投影]` 分隔标记 |

**重要性保护**：importance ≥ 0.7 的消息免于截断。

## LTM 评分与驱逐

**搜索评分**：
```
score = cosine_similarity × 0.55 + effective_importance × 0.25 + time_decay × 0.20

effective_importance = min(1.0, base_importance + 0.1 × min(2.0, log(1 + access_count)))
time_decay = 2^(-age_hours / half_life)
  - fact/preference: 无衰减，永久
  - note: half_life = 48 小时
```

没有可用嵌入模型时，`SearchText` 回退到字符二元组重叠检索（lexical similarity），评分公式不变。

**写入行为**：
- 相同内容+类别已存在：importance 提升 0.05（上限 1.0），刷新 `last_accessed_at`（不修改 `created_at`）
- `MarkSuperseded()` 幂等：`WHERE superseded_by IS NULL`，已被替代的记忆不会被覆盖
- 每次检索命中会 `touch`：`last_accessed_at = now`，`access_count += 1`

**驱逐策略**（超出 `max_memories`）：
1. `compactLowScoreLocked()` — 合并同 category 低分条目（importance 0.3-0.6，>5 条时把较早的合并为一条 `[合并记忆]`）
2. 按 `(importance + 0.1 × min(2, log(1+access_count))) × 0.6 + decay × 0.4 ASC` 删除超出部分（同步删 `memory_embeddings`）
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

## 周期性反思（app/reflection.go）

`ReflectMemory(days, maxMemories)` 从近期 note 类记忆中归纳高阶模式：

1. 拉取最近 N 天的 note 类记忆（默认 7 天、最多 50 条），至少 5 条才触发
2. LLM 归纳反复出现的模式或偏好 → 输出 `{"patterns": [...]}`
3. 每条 pattern 规范化 category（fact/preference）与 kind（memo/decision/lesson），importance 限制在 0.7-0.95
4. 写入 `pending_memories` 待确认队列，source_ids 指向原始 note；**不会自动取代原记忆**
5. 反思提案统一规范化为 user scope；人工 `nexus memory approve <id>` 后写入 LTM 并 `MarkSuperseded` 所有 source_ids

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

`FormatContext()` 把索引和状态注入会话开头；项目记忆优先级高于全局 LTM。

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
