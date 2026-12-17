# AgentNexus 长期记忆现状与五个 Harness 的设计对比

调研日期为 2026-12-17。AgentNexus 基线为 `9bbd28449f0ac184bd6dd81ed847f0b9553ceea7`。本文记录代码行为、独立实验和设计建议，未修改运行逻辑。外部项目依据官方文档与指定版本的源码，未逐一部署实测。

## 结论

**同一工作区的项目决策可以被下一次对话自动读到。保存在 SQLite 里的用户偏好目前不会被主代理自动读到。** 例如，用户说“以后请用中文答复”，即使工具报告保存成功，下一次全新对话仍可能不知道这条要求。用户说“本项目要保留旧版导出格式”，如果代理把它保存为项目决策，新会话会看到一条简短索引。

两者的差异来自读路径。2026-12-09 的 `fb0a88f` 移除了全局长期记忆检索。[当天的架构决策](adr/)要求保留正文、写入和管理能力，检索另行设计。[记忆文档](Memory-System.md#L9-L14)仍描述按问题取前 5 条、相似度阈值 0.5 的旧行为。[当前实现](../go/internal/memory/manager.go#L115-L134)只读取项目文件，[回归测试](../go/internal/memory/port_test.go#L411-L437)还明确要求保存到全局库后不注入。

**建议先解决两件事**。让用户明确确认的偏好在新会话生效，同时确保一个工作区的记录不会在另一个工作区出现。现有项目索引、SQLite、待确认队列和会话存储都能复用。

## 1. 当前哪些内容能进入模型

| 内容 | 保存位置和写入方式 | 新会话中的行为 |
| --- | --- | --- |
| 用户偏好、事实、笔记 | [SQLite](../go/internal/store/schema.go#L46-L83) 的 `long_term_memories`，可由工具、后台提取、压缩和批准提案写入 | 管理端能列出。主代理没有按问题查询这张表的内置工具，也不会自动注入 |
| 项目约定、决策、踩坑 | 工作区 `.agentnexus/`，由 [memory_save](../go/internal/tools/memory_tools.go#L18-L49) 指定 `scope=project` 和 `memo / decision / lesson` | [每轮开始](../go/internal/agent/agent.go#L165-L170)加载有效的 `MEMORY.md` 索引与非空 `state.md`。详情文件可按需读取 |
| 项目工作日志 | [worklog/YYYY-MM-DD.md](../go/internal/memory/project.go#L175-L219)，任务结束写入问题前 80 字，或用 `kind=log` 写入。旧日志在后续写入时按 14 天规则移至 `archive/` | 不进入项目索引，也不会自动注入 |
| 当前对话与恢复 | [会话版本和可见历史](../go/internal/app/recovery.go#L74-L143)、[短期记忆](../go/internal/agent/agent.go#L830-L849) | 恢复原会话时可接续。新建会话不会继承所有旧消息 |
| 折叠的历史原文 | [history_search](../go/internal/tools/history.go#L18-L96)读取 `data_dir/history/*.jsonl` | 需要显式调用。实验显示默认压缩未生成此类文件，已有文件的查询缺少工作区过滤 |
| 人工规则和身份 | [AGENTS.md](../go/internal/prompts/prompts.go#L130-L210)、[Persona](../go/internal/agent/agent.go#L751-L790) | 独立加载。可以长期影响回答，来源是人工配置 |

### 从写入到下一轮

[主会话初始化](../go/internal/app/runtime.go#L259-L309)为每个会话装配独立的 `Manager`、短期记忆和 `LongTerm` 实例，共用同一个 SQLite 数据库。数据库[默认位于](../go/internal/config/paths.go#L9-L45) `~/.agentnexus/memory.db`，可通过配置改变。[子代理](../go/internal/app/subagent.go#L224-L254)另建工具包和 Agent，未装配主会话的记忆管理器。它仍可能按工具权限读取工作区文件。

1. **主动保存**。系统[提示词](../go/internal/prompts/assets/react.txt#L34-L35)要求长期偏好与项目知识分流。[工具](../go/internal/tools/memory_tools.go#L18-L86)默认写用户库，使用固定来源 `agent_written`。项目知识写入 `memo.md`、`decisions.md` 或 `lessons.md`，再在索引追加最多 100 字的摘要。
2. **自动提取**。[每轮结束](../go/internal/agent/agent.go#L630-L635)后异步处理问答。[默认规则](../go/internal/memory/manager.go#L243-L397)在问题和回答中匹配“记住”“以后”“我喜欢”等中文信号。默认关闭的是额外模型门控，命中强信号时仍要调用模型提取。开启门控后，未被规则拒绝的内容还要通过模型判断。关闭会话可能取消排队任务。
3. **压缩转存**。[DrainToLTM](../go/internal/memory/compaction_engine.go#L435-L458)把评分至少 0.7、长度至少 20 字的非工具消息截至 2,000 字，以 `note` 保存。它发生在分段摘要之前，内容可能只是某一轮的临时任务。
4. **手动整理**。[ReflectMemory](../go/internal/app/reflection.go#L22-L122)默认取 7 天内至多 50 条笔记类记录，至少 5 条才调用模型，结果进入待确认队列。可通过 [CLI](../go/internal/cli/memory.go#L34-L45) 的 `nexus memory pending / approve / reject` 或 [API](../go/internal/server/server.go#L81-L91)处理。未发现定时触发器。直接工具写入、自动提取和压缩转存均不经过这条审批路径。
5. **重新加载**。[项目上下文](../go/internal/memory/project.go#L64-L110)经 [buildMessages](../go/internal/agent/agent.go#L779-L805) 和 [AssembleMessages](../go/internal/prompts/prompts.go#L246-L256)加入系统消息。`InitSession(question)` 没用到 `question`，工具执行后的 `RefreshLTMContext` 也只重读项目文件。

[项目索引](../go/internal/memory/project.go#L111-L173)写入时保留约 200 行，读取时只取开头 8,000 字，需有 `- [` 开头的条目。两种限制叠加后，排在末尾的新决策可能先被截掉。`state.md` 取最多 2,000 字，`UpdateState` 在当前 Go 代码中只有测试调用。自动写工作日志并不会同步更新当前状态。项目生成的[忽略规则](../go/internal/memory/project.go#L12-L25)只覆盖状态、日志和归档，分享仓库前应检查其余文件。

### 保存、更新和遗忘的实际边界

- [Save](../go/internal/memory/long_term.go#L45-L86)按正文与类别精确去重，重复写入提升重要性并刷新访问时间。表中有 `session_id`，缺少直接的工作区字段。`agent_written` 和 `curator` 这类来源也无法定位原始会话。存在 [CheckConflict](../go/internal/memory/conflict.go#L22-L41) 函数，未见生产写入路径调用。
- [默认上限](../go/internal/config/defaults.go#L14-L23)为 1,000 条。[超限时](../go/internal/memory/long_term.go#L176-L299)先合并同类低分条目，再按重要性、访问计数和新近程度驱逐。过期清理只在驱逐的部分路径执行，笔记类天数取固定表中的 90，未使用传入的 `TTLDays`。不能承诺设置的保留期到了就删除。`fact` 和 `preference` 仍受容量驱逐影响。
- [自动提取](../go/internal/memory/conflict.go#L56-L79)在写库前遮盖正文与上下文中识别出的个人信息。它发生在调用提取模型之后。工具直写、项目日志和压缩转存未经过同一处理。恢复自动读取前，应统一处理这些来源，避免把旧笔记直接发送给模型。
- [反思提案](../go/internal/app/reflection.go#L78-L119)会把模型返回的 `project` 改成 `user`，并将整批来源 ID 分给每条提案。[批准用户提案](../go/internal/memory/long_term.go#L417-L470)会把关联来源标为已替代。一条结论可能影响其他无关笔记。[桌面端](../desktop/src/pages/MemoryPage.tsx#L46-L89)显示 `patterns_saved`，后端实际增加的是 `patterns_proposed`。看到保存数为 0 时仍可能有新提案。
- [最近列表](../go/internal/memory/long_term.go#L300-L347)未排除已替代记录，`ClearAll` 只删除 `long_term_memories` 行。待确认提案、项目文件、会话历史各有自己的生命周期。“清空长期记忆”不能保证旧内容不会再次出现。

## 2. 独立实验

Windows AMD64，Go 1.26.0。通过 Go 测试覆盖文件在仓库外临时加入探针，沿用 [portRuntimeConfig](../go/internal/app/port_runtime_test.go#L13-L29) 创建独立目录及数据库。使用真实 `Runtime.CreateSession`、工具和 SQLite，压缩及反思使用固定模型响应。观察的是候选上下文和读写结果，未向在线模型发送测试数据，也未评估模型是否遵循这些信息。

| 操作 | 观察结果 |
| --- | --- |
| 工作区 A 保存用户偏好 `preferenceAlpha` 和项目决策 `decisionBeta`。在 A 新建会话，两词都写入查询 | SQLite 最近列表有偏好。`InitSession` 中只有项目决策命中 |
| 同一运行时在工作区 B 新建会话 | SQLite 最近列表仍有偏好，`InitSession` 中两词均未命中 |
| A 追加 12 条测试消息，强制触发压缩并收到 `complete` | `HistoryDir` 为空，预期的 `history/<session>.jsonl` 不存在 |
| 仅在探针中设置归档目录，写入一条 A 的测试记录，从 B 调用 `history_search` | 返回了 A 的会话 ID。该结果针对已有归档，不代表默认安装已产生泄漏 |
| 写入 5 条笔记，让反思模型返回 1 条 `project` 提案 | 实际得到 1 条 `user` 提案，工作区为空，来源含全部 5 条笔记，直接保存数为 0 |

[压缩引擎构造函数](../go/internal/memory/compaction_engine.go#L152-L159)未设置归档目录，[写入函数](../go/internal/memory/compaction_engine.go#L397-L415)遇到空目录直接返回，[原有测试](../go/internal/memory/port_compaction_test.go#L404-L421)手动设置了目录。这解释了测试通过与默认运行结果之间的差异。**先限制读取范围，再补齐归档写入**，否则可能扩大跨项目可见的数据量。

在 `go/` 下运行 `go test -count=1 ./internal/memory ./internal/prompts ./internal/app ./internal/agent ./internal/tools ./internal/store`，六个包合计 419 项通过。上表的临时探针另计，未加入仓库。

## 3. 五个 Harness 如何跨会话记忆

| 项目与一手资料 | 如何写入和整理 | 如何读回 | 对 AgentNexus 的启示 |
| --- | --- | --- | --- |
| [Claude Code 官方文档](https://code.claude.com/docs/en/memory#auto-memory) | 人工规则与自动笔记分开。自动笔记默认保存在用户目录，按仓库划分，同仓库多个 worktree 共用 | 开启后启动时读 `MEMORY.md` 前 200 行或 25 KB，先到为准。主题文件按需读。`/memory` 可检查与控制 | 已有索引可以保留。给条目加详情定位，预算将满时主动整理，避免静默截掉新决策 |
| [Codex 本地记忆](https://learn.chatgpt.com/docs/customization/memories#how-local-codex-memories-work) · [两阶段流程](https://github.com/openai/codex/blob/748ab55ca7de0b647d9a7a9d9a8e70e00f28666d/codex-rs/memories/README.md) · [v2 整理模板](https://github.com/openai/codex/blob/748ab55ca7de0b647d9a7a9d9a8e70e00f28666d/codex-rs/memories/write/templates/memories/consolidation_v2.md) | 启用后后台筛选已空闲的合格会话，逐会话提取，可无产出。再串行整理，按使用和时间选择输入，保留证据 | v2 模板要求生成新会话可用的短摘要和工作线索。可分别控制当前聊天能否读取、能否贡献未来记忆。不同版本的存储布局有差异 | 优先让提案关联具体证据。允许无产出，避免把一次性任务推断为长期偏好 |
| [Gemini CLI 记忆文件](https://github.com/google-gemini/gemini-cli/blob/34a994f4e4b4017ff3682df2a6da949073b3cbea/docs/tools/memory.md) · [加载层次](https://github.com/google-gemini/gemini-cli/blob/34a994f4e4b4017ff3682df2a6da949073b3cbea/docs/cli/gemini-md.md) | 当前文档使用文件编辑工具，区分全局个人偏好、项目私有笔记、仓库共享规则 | 全局和工作区规则分层加载，访问子目录时再发现局部指令。`/memory show` 和 `reload` 可检查、刷新 | 补充“仅本项目、仅本人”这一范围，避免项目私有信息进入团队文件或全局偏好 |
| [Hermes Agent 记忆工具](https://github.com/NousResearch/hermes-agent/blob/6b22377b787febd5af6055ed1a057e9b627a0c75/tools/memory_tool.py) · [历史查询](https://github.com/NousResearch/hermes-agent/blob/6b22377b787febd5af6055ed1a057e9b627a0c75/tools/session_search_tool.py) | `USER.md` 存用户画像，`MEMORY.md` 存代理笔记，按字符限额增改删 | 会话开始固定快照，轮中落盘不改提示词前缀。另用 SQLite FTS5 查会话原文，支持按消息定位上下文，过滤部分自动化来源 | 把“每次都该知道”和“需要时再查证”拆开。保留回看原文的能力 |
| [OpenClaw 官方文档](https://docs.openclaw.ai/concepts/memory) · [来源与删除](https://docs.openclaw.ai/concepts/memory-provenance) | 用户画像、长期决策、每日记录分别保存。默认可在压缩前触发独立保存步骤，再从日记中归纳长期内容 | 精选内容启动加载，历史笔记可搜索后按路径读片段。支持关键词及语义混合查询，并限制不可信文件自动进入上下文 | 压缩时优先保留可追溯的事件，后续再决定哪些结论能影响新会话 |

这些方案的主要取舍是常驻内容成本、遗漏风险和维护成本。短索引容易审阅，但依赖持续整理。按需工具节省提示词空间，但模型可能忘记调用。后台归纳能发现跨会话模式，也会带来模型费用、过期结论和错误归因。对个人本地开发助手，可以先验证最常用的偏好和项目决策，再按实际漏召回案例增加复杂度。

## 4. 建议的第一版与验收方式

以下为设计建议，尚未实施。建议沿用现有本地存储，第一版不引入额外模型服务或独立搜索服务。仓库有[历史组件移除检查](../go/guard/removed_stack_test.go#L37-L74)，将来如要恢复通用检索接口，应先明确新的设计决策和测试边界。

| 范围 | 例子 | 保存与读取建议 |
| --- | --- | --- |
| 个人全局 | “以后默认用中文回答” | 由用户明确指定或确认。SQLite 保存少量生效偏好，新会话自动带入。用户当前明确要求优先 |
| 个人项目 | “我本机的测试服务走 8082” | SQLite 绑定本地工作区，默认不跨目录、不进 Git。需要跨 worktree 共享时显式选择 |
| 项目共享 | “旧版导出格式需保留到客户迁移结束” | 使用可审阅的项目 Markdown，附原因、适用条件、详情位置。用户确认后才发布到共享文件 |
| 会话证据 | “当时哪条命令失败，原始错误是什么” | 保留在可见会话历史。先校验工作区、会话与版本，再按需返回原文片段和来源。默认不注入 |

**落地顺序**

1. **隔离和纠错**。归档、提案、精确去重、合并和删除均使用相同的作用域。旧数据无法推断归属时保留供本人检查，默认不自动加载。反思只引用支持该结论的消息；项目归属不明时保持待确认。统一各入口的敏感信息处理，外部材料和工具输出不能自行升级为指令。
2. **让少量可信内容自动生效**。在 `InitSession` 拼装已确认偏好和当前项目短索引，统一限制总长度，优先保留用户明确置顶和最新修订。将候选、已替代、已过期和已撤销条目排除在读取之外。记忆页分别显示“已保存”和“本轮已提供给模型”，支持查看来源、更正、撤销和暂停读写。
3. **补足按需回查**。优先评估复用[已有会话表](../go/internal/store/schema.go#L97-L135)和可见版本，减少重复存放原文。先用错误码、路径、命令、日期以及中文短语做试题。只有确认关键词无法覆盖同义表达后，再评估更复杂的方案。子代理默认只接收主代理为当前任务挑出的材料。

**建议验收用例**

- 新建会话能使用已确认偏好。当轮用户临时要求英文，不改写默认中文。以后明确改为英文，旧偏好不再进入上下文。
- A、B 两个工作区使用相同关键词和相反的约定。项目索引、历史查询、反思和子代理均不得把 A 的私有内容带到 B。
- 归纳 5 条笔记中相关的 2 条，批准后另外 3 条仍然有效。删除或撤销后，新会话和后续整理不会自动恢复已撤销结论。
- 填满项目索引后追加一条关键修正，下一轮仍能看到它。启动上下文可显示来源和实际占用，用户能分辨哪些资料按需读取。
- 使用固定跨会话样本分别测量正确记忆进入提示词的比例、答案实际采用率、误带入率、跨工作区命中数、额外输入 token 和首轮延迟。跨工作区私有记录命中数目标为 0。其余指标先测现有基线，再决定预算。
