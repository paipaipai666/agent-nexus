# AgentNexus 架构与性能实测

**进度更新**　[第 5 节记录修复、复测数据与验证结果](#5-修复与复测)。下方原始审计保留修复前的时态与测量值。最终本地测试中，1,024 片突发整轮中位数由 564.72 ms 降至 18.01 ms，2,000 条历史的首屏响应由 2,143,064 B 降至 54,272 B。

2026-12-13 ｜ `main` · `e73b89c495f48f236d37b0d4d6daa3ab934babe8` ｜ 桌面端 `0.2.18`

**先保住任务和历史记录的一致性，再优化事件写入。** 当前瓶颈集中在同一项工作由多层分别管理。HTTP 和 WebSocket 各自决定是否启动任务，历史列表、检查点和模型上下文各自决定哪些消息可见，流式显示和断线回放各自使用不同的事件序号。现有 Go 包依赖检查通过。本次证据支持在现有进程中收拢这些职责，没有显示需要拆服务或更换数据库。

| 顺序 | 用户影响 | 重现结果 | 改动重点 |
| --- | --- | --- | --- |
| 1 | 重试可能再跑一遍任务 | 相同 ID 走 WebSocket 两次，模型被调用两次，5/5 复现 | 运行时统一受理，并以已落库的回执决定是否启动 |
| 2 | 重开会话或撤销后，模型与界面看到的历史不同 | 重启后 5/5 缺少上文标记，分支撤销后 5/5 仍返回已撤销消息 | 统一会话实例、可见消息范围及检查点事务 |
| 3 | 流式输出反复写盘，断线后可能多发或漏发 | 1,024 个正文片段产生 1,024 条正文记录。续传可收到 10、5 或 0 条，预期均为 5 条 | 先统一续传语义，再将即时显示和持久化分开 |
| 4 | 搜索时其他操作排队，打开长历史需要大量渲染 | 1,000 个会话下，查询是否存在的连接等待中位数 134 毫秒。2,000 条历史挂载 14,000 个后代元素 | 减少共享连接占用，按需加载可见历史 |

**范围。** 审查了 Go 运行时、模型流式回调、SQLite、HTTP、WebSocket 和 React 聊天历史。用本机回环模拟模型及合成数据，未读取真实会话内容，未调用付费模型。仅添加本记录和[逐次原始数据](./2026-12-13-architecture-performance.jsonl)。没有修改产品实现、配置、数据库结构或提交代码。下文的对照只用于定位成本，没有修复提交和上线后的性能数字。

## 1. 相同提交 ID 仍会执行多次

同一会话提交相同正文和 `client_message_id`，等第一次完成，再发第二次。随后关闭运行时，沿用同一临时数据库新建运行时，恢复会话并第三次提交。每种传输方式独立重复 5 组。WebSocket 每次建立新连接，模拟模型回复固定为 `pong`。三次请求返回同一 `run_id`。

| 入口 | 首次累计调用 | 第二次累计调用 | 重启再发后的累计调用 | 前两次的消息 / 检查点 |
| --- | ---: | ---: | ---: | ---: |
| HTTP | 1 | 1 | 2 | 2 / 1 |
| WebSocket | 1 | 2 | 3 | 4 / 2 |
| 预期 | 1 | 1 | 1 | 2 / 1 |

- `docs/failure-recovery-verification.md:12` 已约定重启后重复提交也应返回原任务。`go/internal/server/ws.go:144,183` 丢弃 `ClaimSubmission` 的创建结果并传入非空 run ID。`go/internal/app/runtime.go:381` 只在 run ID 为空时检查重复。HTTP 传入空值，但已有回执只查内存中的 `submissions`，重启后为空。相同数据已有持久化读取路径，见 `go/internal/server/server.go:359`。
- `go/integration/e2e_test.go:169` 直接调用运行时。`go/internal/server/contract_test.go:608` 检查重启后查回执和不同正文冲突。两者都没有覆盖相同正文在 WebSocket 上重发的行为。`desktop/src/components/session/SessionManager.tsx:426` 的重试会复用 pending ID。
- **建议**　HTTP、WebSocket 共用一次原子受理。新提交才执行，已完成的返回原结果，执行中的只跟随状态，内容不一致继续拒绝。若进程在外部操作后、写回执前崩溃，应明确返回待核实状态，不能凭空保证外部操作只执行一次。
- **验收**　同一 ID 跨通道、重连、重启、并发重试均只有一次模型调用和一次检查点提交。用有计数器的模拟工具单独测副作用。当前实测证明模型重复调用，未实测真实工具重复执行或实际账单。

## 2. 会话恢复和撤销有三处可复现的偏差

### 历史仍在，模型看不到上一轮

在首轮问题末尾放置唯一标记。第二轮发起追问，捕获发给模型的原始请求体。销毁运行时，用同一数据库重开，通过桌面端使用的恢复及历史接口读取，再问同一句话。5 组均为重启前带标记，恢复后历史接口有 4 条消息且带标记，短期记忆有 0 条，追问请求体不含标记。

`go/internal/app/runtime.go:173,217` 初始化空的短期记忆。`go/internal/agent/agent.go:764,830` 从短期记忆构造最近对话。历史接口 `go/internal/server/routes_misc.go:102` 直接读版本存储。旧测试 `go/internal/app/port_runtime_test.go:194` 只检查会话标识、工作区与对象存在。

### 撤销后取错窗口，分支上的检查点计数也会错

- 31 轮撤销到第 30 轮，取最近 50 条。历史接口是第 6 至 30 轮，短期记忆是第 1 至 25 轮。3 次追问均包含第 25 轮，缺少第 30 轮。`go/internal/server/routes_misc.go:692` 调用 `RestoreSnapshot(50)`，`go/internal/store/version.go:465,488` 从头升序取前 50 条。
- 只用 HTTP 依次发 A、B，撤销 B，再发 C、D，撤销 D。5 次均显示检查点已回到 C，但历史仍含 A、C、D。提交 C 时只剩 4 条消息，检查点却存了 6。`go/internal/app/runtime.go:518` 在清理旧分支**前**取全表中本会话的消息数，`go/internal/store/version.go:61` 清理后仍将旧计数写入检查点。
- **建议**　提交事务先裁掉旧分支，再确定可见边界并写检查点，校验每次读写错误。历史、启动恢复、撤销、重做和跳转共用同一个以当前检查点为上界的读取逻辑。明确旧数据中缺失或虚高计数的兼容策略。直接替换成事务外的 `COUNT(*)` 仍会写错数量。

### 并行恢复同一个 ID 会产生多份运行状态

每组使用一个仅存在于数据库的会话，同步放行多个 `RestoreSession` 调用。记录不同指针数、注册表大小和关闭运行时 50 毫秒后的 `extractionWorker` 栈数增量，各重复 5 次。

| 同时请求 | 不同实例 | 注册实例 | 关闭后剩余 worker | 探针再逐一关闭所有实例后 |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 1 | 1 | 0 | 0 |
| 2 | 2 | 1 | 1 | 0 |
| 8 | 8 | 1 | 7 | 0 |

`go/internal/app/runtime.go:173–200` 在查缓存与注册之间初始化对象，两个步骤单独加锁。`go/internal/memory/manager.go:94,281` 每次创建都会启动后台协程。`Runtime.Close` 只能枚举最后注册的对象。这是并发条件下的复现，未统计正常桌面使用中的发生频率。

**建议**　同一会话 ID 正在恢复时，让后续请求等待同一个初始化结果。完成上下文恢复后再发布实例，失败时清理已启动的资源并允许重试。不同会话继续并行。验收时要求返回同一指针，关闭后后台协程增量为零。

## 3. 流式响应在发送前同步写库，续传游标也不一致

### 相同最终正文，仅改变片段数

本机 HTTP 模型一次返回预先生成的 OpenAI 兼容 SSE，正文固定为 4,096 字节。每次新建会话后计时，运行实际 `Session.RunTurn`。测量从调用到返回的墙钟时间、原始回调累计耗时和落库行数。发给上层的事件在内存中收集，无 WebSocket 发包和界面绘制。逐次验证只调用一次模型、拼接文本与最终答案都完全相同。每个条件预热 2 次，轮换顺序测量 20 次。

| SSE 片段 | 调用方式 | 正文事件行 | 整轮中位数 | 整轮 P95 | 回调累计中位数 |
| ---: | --- | ---: | ---: | ---: | ---: |
| 1 | 当前路径 | 1 | 7.05 ms | 10.56 ms | 0.60 ms |
| 128 | 当前路径 | 128 | 76.82 ms | 101.22 ms | 68.57 ms |
| 1,024 | 当前路径 | 1,024 | 551.66 ms | 652.12 ms | 539.79 ms |
| 1,024 | 测试中每 32 片合并一次回调 | 32 | 25.22 ms | 36.50 ms | 16.95 ms |

1,024 片时，逐次计算回调占整轮的比例，中位数为 97.5%。这段回调还包含事件映射、序列化和内存收集。不能把整个占比归为磁盘硬件耗时。

- `go/internal/agent/agent.go:974` 的原生工具策略逐片发事件。`go/internal/app/runtime.go:450,468,785` 映射成 `token` 和 `reasoning`，先调用 `RecordEvent` 再通知客户端。`go/internal/store/timeline.go:11,33,40` 跳过的名称是 `stream_token` 和 `stream_reasoning`。实际名称不匹配，每片执行一次独立 INSERT。上述总行数还各有一条接收回执和一条恢复记录。
- 独立调用存储层 256 次，每种名称预热 1 组后测 10 组。实际名称分别写出 256 行，中位数 141.30 和 143.64 ms。跳过名单中的两个名称均写出 0 行。该对照验证了写入路径，但直接丢弃片段会影响回放。

### 固定攒满 32 片会拖慢首段

改为每隔 20 ms 从回环服务刷新一片，共 64 片，每片 4 字节。两种方式交替，预热 1 次后各测 6 次。首段从 `RunTurn` 开始计到第一次接收正文事件。

| 方式 | 首段中位数 | 整轮中位数 |
| --- | ---: | ---: |
| 当前路径 | 4.28 ms | 1,268.23 ms |
| 测试中每 32 片合并 | 625.97 ms | 1,274.92 ms |

在这个速率下，模型输出间隔覆盖了单次写入的时间。不能把突发负载的差距换算成真实聊天的整体提速。建议把批处理放在持久化一侧，实时推送独立进行。

### 续传会漏事件或重复发事件

桌面 `desktop/src/services/ws.ts:24,43,70` 传当前运行的 `seq`。服务端 `go/internal/server/ws.go:56` 和 `go/internal/store/timeline.go:70` 用它比较全表行号 `id`，先读该会话最多 2,000 条，再过滤运行。测试在同一个临时库里依次创建三组会话，每组目标运行都有 10 条 `thinking` 事件，客户端已收到第 5 条。建立真实回环 WebSocket，发 ping，收至 pong 为止，各测 5 次。

| 会话内旧事件 | 目标运行首条数据库 ID | 预期事件序号 | 实收事件序号 |
| ---: | ---: | --- | --- |
| 0 | 1 | 6–10 | 6–10 |
| 20 | 31 | 6–10 | 1–10 |
| 2,050 | 2,091 | 6–10 | 无 |

这验证了传输层返回的事件差异，未断言最终 UI 一定丢失答案。桌面还有恢复查询和部分去重。数据库回放还需核对实时 `tool_call/tool_result` 和存储 `tool_start/tool_done` 的映射。

**建议**　明确每次运行的事件顺序，实时推送和回放共用序号生成及事件映射。按会话、运行和序号过滤后再分页，覆盖首包前断线及跨页追赶。定义哪些事件必须持久化，哪些可由文本快照和增量重建。若使用有界写入队列，按时间或体积提交，完成、取消、失败时处理尾段与写入错误。验收同时检查首段延迟、输出完整性、续传缺口、崩溃后的恢复边界和最终回执。

## 4. 共享数据库连接的耗时和长历史开销

### 搜索等待

每个临时会话有 10 轮共 20 条消息和 10 个检查点，每轮问题 128 字节、回答 1,920 字节。调用侧边栏使用的 `RecentSessions(50,0,query)`。在搜索占用连接后 1 ms，另起一次 `SessionExists`，用 `DB.Stats().WaitDuration` 增量核对等待。每种条件预热 2 次、实测 15 次。

| 会话数 | 空查询中位数 | 搜索无匹配中位数 | 并发存在性查询中位数 | 其中等待连接中位数 |
| ---: | ---: | ---: | ---: | ---: |
| 100 | 0.52 ms | 13.54 ms | 11.87 ms | 11.82 ms |
| 1,000 | 1.57 ms | 136.31 ms | 134.26 ms | 134.26 ms |

空闲时连接等待为零。`go/internal/store/store.go:57` 限制为单连接。`go/internal/store/sessions.go:57` 用 `instr(lower(...))` 检查消息和检查点正文，无匹配时会遍历候选文本。前端防抖只控制请求发起频率。建议先让过期搜索能取消，评估按会话维护可检索文本及独立只读连接的代价。应保留中文子串匹配、顺序和分页语义，验证写入并发与每连接设置后再调整连接数。

### 旧任务恢复

在一条有效恢复记录后增加其他会话的正文事件，比较 `GetRunRecovery` 和已知会话 ID 时使用现有唯一索引的点查。两者都校验解码出的 `status`。预热 2 次、测 20 次，点查每个样本做 50 次取平均。

| 后续其他事件 | 当前按运行 ID 读取 | 带会话 ID 和 `seq=-2` 的对照 |
| ---: | ---: | ---: |
| 100,000 | 12.33 ms | 0.011 ms |
| 300,000 | 31.59 ms | 0.012 ms |

`EXPLAIN QUERY PLAN` 分别为 `SCAN session_events` 与 `SEARCH session_events USING INDEX sqlite_autoindex_session_events_1 (session_id=? AND run_id=? AND seq=?)`。见 `go/internal/store/timeline.go:214`、`go/internal/store/schema.go:13`、`go/internal/app/runtime.go:542`。这是查询较早任务的压力场景，最新任务无需倒扫这么多记录。建议先在回执查询等已经知道会话 ID 的路径复用索引，保留仅有运行 ID 的兼容路径，先核对旧记录是否都使用 -2。

### 会话收尾与历史首屏

2,000 条交替的用户、助手消息，正文约 2 MiB。当前检查点覆盖全部消息。每个条件预热 2 次、轮换测 20 次。`AllMessages` 每样本取 5 次平均，计数取 100 次平均，HTTP 处理器通过 `httptest.NewRecorder` 运行。分配量是 Go 进程累计分配增量，包含响应缓冲，不能当作常驻内存。

| 操作 | 中位数 | P95 | 分配中位数 | 响应字节 |
| --- | ---: | ---: | ---: | ---: |
| `AllMessages` 后取长度 | 6.20 ms | 8.05 ms | 3.21 MB | — |
| 仅按会话统计行数，对照 | 0.088 ms | 0.141 ms | 692 B | — |
| 历史接口 `limit=0` | 28.10 ms | 34.01 ms | 11.16 MB | 2,143,064 |
| 历史接口 `limit=50` | 7.92 ms | 9.17 ms | 0.37 MB | 53,637 |

`go/internal/app/runtime.go:518` 和 `go/internal/app/recovery.go:67` 读取全部消息仅为取长度。应与第 2 节的版本事务问题一起消除。`go/internal/store/version.go:129` 的当前限量读取仍需界定检查点范围，实际耗时不会按字节数同比下降。

`desktop/src/pages/ChatPage.tsx:340,850` 在缺少缓存时请求全部历史并渲染所有消息。用生产模式 React 和 jsdom 单独调用真实的 `transformHistoryMessages` 和 `MessageBubble`，从解析合成 JSON 到同步挂载完成。禁用首屏入场动画，与恢复流程一致。预热 2 次，实测 12 次。

| 首次挂载消息数 | DOM 后代元素数 | 解析转换及挂载中位数 | 其中转换中位数 |
| ---: | ---: | ---: | ---: |
| 50 | 350 | 3.13 ms | 0.07 ms |
| 500 | 3,500 | 38.11 ms | 0.36 ms |
| 2,000 | 14,000 | 268.09 ms | 1.59 ms |

组件测试不包含 Electron 的实际布局、绘制和网络，不能与 HTTP 时间相加估算用户整页等待。`desktop/src/utils/historyTransform.ts:133` 会将原始 `assistant` 转成 `system`，所以此场景使用已有的折叠展示，未模拟大量 Markdown 解析。建议先取最近一页，向上翻阅时按稳定的消息 ID 加载更早内容并保持滚动位置。现有接口只设 `limit=50` 会失去查看更早内容的入口，还需验证跨页工具分组、检查点切换与缓存。

## 测量环境、复测与限制

- Windows x64，系统版本 10.0.26100，Intel Core i7-12650H，16 个逻辑处理器，约 31.7 GiB 内存。Go 1.26.0，GOMAXPROCS 16，modernc.org/sqlite v1.64.0，SQLite 3.54.1，WAL，synchronous=2。Node 24.15.0，React 19.2.6，jsdom 29.1.1，esbuild 0.25.12，Vitest 4.1.7。
- 数据在 Windows 用户临时目录的独立文件数据库中生成。墙钟计时，毫秒为单位。中位数取排序后正中值，偶数取中间两项均值。P95 取排序后第 `ceil(0.95 × 样本数)` 项。短操作受计时分辨率影响，记录中的零不能说明没有成本。未剔除异常值。MB 按十进制计算。
- [原始 JSONL](./2026-12-13-architecture-performance.jsonl) 中 `round=1` 是分组运行的首轮，上文表格均采用这一轮。`round=2` 使用文末完整命令。两轮均使用同一提交，独立临时数据。每轮的功能观察结果完全一致。首轮部分探针和第二轮复测期间有仓库扫描并行运行，未锁定 CPU 频率或排空系统缓存。两轮不是两个代码版本。

| 核对项，中位数 | 首轮 | 完整复测 |
| --- | ---: | ---: |
| 1,024 片突发，原路径 / 合并回调 | 551.66 / 25.22 ms | 576.12 / 26.80 ms |
| 每秒 50 片，首段原路径 / 合并回调 | 4.28 / 625.97 ms | 4.69 / 630.21 ms |
| 1,000 会话搜索无匹配 | 136.31 ms | 151.72 ms |
| 2,000 条历史，处理器返回全部 / 最近 50 条 | 28.10 / 7.92 ms | 27.22 / 8.09 ms |
| jsdom 挂载 2,000 条 / 50 条 | 268.09 / 3.13 ms | 255.77 / 3.07 ms |

### 现有测试与诊断边界

- 在 `desktop` 运行 `rtk proxy node node_modules/vitest/vitest.mjs run --reporter=dot`，47 个文件、272 个测试通过。存在 React `act` 和 PostCSS 模块类型警告。没有启动打包后的 Electron，也没有运行浏览器端到端测试。
- 在 `go` 对工作区运行 `rtk proxy go test -count=1 ./guard ./internal/config ./internal/react ./internal/llm ./internal/store ./internal/agent ./internal/memory ./internal/app ./internal/server ./integration`。后 9 个包通过。`TestRepositoryHasNoRemovedStackContent` 首次失败，耗时 163.17 s。为区分本地文件与仓库内容的影响，在同一目录单独运行 `rtk proxy go test -count=1 -run '^TestRepositoryHasNoRemovedStackContent$' -v ./guard`，150.60 s 后报告遍历本地 pytest 缓存目录时访问被拒。未更改权限或清理用户文件。
- 在新的临时目录中选取导出路径 `$archive`，用 `rtk proxy git archive --format=zip -o "$archive" e73b89c` 导出同一提交，解压至空目录，在其中的 `go` 运行 `rtk proxy go test ./... -count=1`。干净副本的 `guard` 包通过，耗时 2.959 s。全套 21 个包通过，2 个包失败，另有 4 个包无测试。
- `internal/hooks` 的 `TestHookTimeoutIsRecorded` 在清理临时目录时提示文件仍被占用。为排除包间并发影响，在干净副本单独运行 `rtk proxy go test -count=1 -run '^TestHookTimeoutIsRecorded$' -v ./internal/hooks` 仍复现。尚未确认具体占用进程。
- `internal/tools` 的 `TestShellExecNativeBackend`、`TestWindowsNativeSandboxRunsAndBlocksOutsideWrite`、`TestWindowsNativeSandboxTimeoutKillsTree`、`TestWindowsNativeSandboxTimeoutReturnsWhenJobTerminationFails` 均在创建 Windows 低完整性令牌时报告参数错误。未降低隔离级别。尚未区分宿主权限和实现问题，没有依据将这些失败归因于本次测得的性能问题。
- 未测真实模型端到端延迟、计费、真实项目数据库规模、渲染帧率、崩溃丢失窗口或长时间运行的进程内存。本记录中的优先级依据是复现的正确性问题、受影响路径和测得成本。

## 复现方法

使用本文提交对应的源码、已安装的 `desktop/node_modules` 和缓存好的 Go 依赖。在仓库根目录运行下面的 PowerShell 命令。它从本文提取两个测试程序，写入新的系统临时目录。Go 使用 `-overlay` 给测试编译器添加虚拟测试文件，复用 `go/integration/e2e_test.go` 的 `newRuntime` 和 `upload_integration_test.go` 的请求工具。仅访问回环地址，临时数据库由 Go 测试清理。两份输出保留在命令打印的目录，提取每行 `PROBE ` 后面的 JSON 即可与原始数据核对。

```powershell
rtk proxy python -c "
from pathlib import Path
from tempfile import mkdtemp
import os,json,subprocess
root=Path.cwd()
doc=(root/'log/2026-12-13-architecture-performance.md').read_text(encoding='utf-8')
d=Path(mkdtemp(prefix='an-probes-'))
print(d, flush=True)
fence=chr(96)*3
for lang,target in [('go','probe.go'),('javascript','ui.cjs')]:
    code=doc.split(fence+lang+chr(10),1)[1].split(fence,1)[0]
    (d/target).write_text(code,encoding='utf-8')
mapping={str(root/'go/integration/auditprobe_test.go'):str(d/'probe.go')}
(d/'overlay.json').write_text(json.dumps({'Replace':mapping}),encoding='utf-8')
env=dict(os.environ,AGENTNEXUS_HOME=str(d/'home'),GOPROXY='off',GOTELEMETRY='off')
for cwd,cmd in [('go',['go','test','-count=1','-timeout=4m','-v','-overlay='+str(d/'overlay.json'),'-run','^TestProbe','./integration']),('desktop',['node',str(d/'ui.cjs')])]:
    result=subprocess.run(['rtk','proxy']+cmd,cwd=root/cwd,env=env,capture_output=True)
    (d/(cwd+'.txt')).write_bytes(result.stdout+result.stderr)
    result.check_returncode()
    print(cwd,sum(s.startswith(b'PROBE ') for s in result.stdout.splitlines()),flush=True)
"
```

按统计项分组时，以 `case` 加 `n`、`mode`、`group`、`chunks`、`scoped`、`kind`、`via` 或 `prior` 区分条件。原始记录共 1,408 行。每轮 704 行，其中 701 条测试观测、1 条环境信息、2 条查询计划。原始文件额外标注了轮次 `round`。各次测量会有波动。探针通过表示测试输入和结果可读取，异常行为以各字段值为准。

<details>
<summary>Go 测量程序</summary>

```go
package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"agentnexus/internal/app"
	"agentnexus/internal/llm"
	"agentnexus/internal/server"
	"github.com/gorilla/websocket"
)

type measure map[string]any

func emitRow(m measure) {
	b, e := json.Marshal(m)
	check(e)
	fmt.Println("PROBE", string(b))
}
func check(e error) {
	if e != nil {
		panic(e)
	}
}
func require(b bool) {
	if !b {
		panic("unexpected fixture or result")
	}
}
func session(r *app.Runtime, w string) *app.Session {
	s, e := r.CreateSession("", "", w)
	check(e)
	return s
}
func handler(r *app.Runtime) http.Handler { return server.New(r, "127.0.0.1", 0, "").Handler() }
func request(url string, m measure) measure {
	method := "POST"
	var body any = m
	if m == nil {
		method = "GET"
		body = nil
	}
	code, result, e := integrationJSONRequest(method, url, body)
	check(e)
	require(code == 200)
	return result
}
func dial(url, id, suffix string) *websocket.Conn {
	c, _, e := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(url, "http")+"/api/ws/agent/"+id+suffix, nil)
	check(e)
	check(c.SetReadDeadline(time.Now().Add(15 * time.Second)))
	return c
}
func readFrame(c *websocket.Conn) measure {
	var m measure
	check(c.ReadJSON(&m))
	return m
}
func submit(url, mode string, s *app.Session) string {
	m := measure{"client_message_id": "same-id", "content": "hello?", "session_id": s.ID}
	if mode == "http" {
		result := request(url+"/api/chat", m)
		require(result["status"] == "finished" && result["answer"] == "pong")
		return result["run_id"].(string)
	}
	c := dial(url, s.ID, "")
	defer c.Close()
	m["type"] = "send_message"
	check(c.WriteJSON(m))
	for {
		f := readFrame(c)
		require(f["type"] != "submission_rejected" && f["type"] != "error")
		if f["type"] == "done" {
			require(f["status"] == "finished" && f["answer"] == "pong")
			for s.IsRunning() {
				time.Sleep(time.Millisecond)
			}
			return f["run_id"].(string)
		}
	}
}
func TestProbeContract(t *testing.T) {
	for trial := 1; trial <= 5; trial++ {
		for _, mode := range []string{"http", "ws"} {
			r, w, _, p := newRuntime(t)
			s := session(r, w)
			ts := httptest.NewServer(handler(r))
			id := submit(ts.URL, mode, s)
			calls := p.count()
			other := submit(ts.URL, mode, s)
			after := p.count()
			history, e := s.Version.GetMessages(0)
			check(e)
			checkpoints, e := s.Version.ListCheckpoints(10)
			check(e)
			ts.Close()
			r.Close()
			restarted, e := app.NewRuntime(r.Config)
			check(e)
			t2 := httptest.NewServer(handler(restarted))
			s2, e := restarted.RestoreSession(s.ID, "")
			check(e)
			again := submit(t2.URL, mode, s2)
			emitRow(measure{"case": "duplicate", "trial": trial, "via": mode, "same_run": id == other && id == again, "calls": []int{calls, after, p.count()}, "messages_after_two": len(history), "checkpoints_after_two": len(checkpoints)})
			t2.Close()
			restarted.Close()
		}
		r, w, _, p := newRuntime(t)
		s := session(r, w)
		marker := "an_history_marker_83127"
		previous := strings.Repeat("previous ", 10) + marker + "?"
		a := s.RunTurn(t.Context(), previous, "one", "", nil, nil)
		b := s.RunTurn(t.Context(), "what was my last marker?", "two", "", nil, nil)
		require(a.Answer == "pong" && b.Answer == "pong")
		before := strings.Contains(p.lastBody(), marker)
		r.Close()
		restarted, e := app.NewRuntime(r.Config)
		check(e)
		ts := httptest.NewServer(handler(restarted))
		restore := request(ts.URL+"/api/session/restore", measure{"skill": s.ID})
		require(restore["session_id"] == s.ID)
		hist := request(ts.URL+"/api/memory/short/history?limit=0&session_id="+s.ID, nil)
		raw, e := json.Marshal(hist)
		check(e)
		s2, ok := restarted.GetSession(s.ID)
		require(ok)
		n := len(s2.Memory.ShortTerm.All())
		result := request(ts.URL+"/api/chat", measure{"session_id": s.ID, "client_message_id": "three", "content": "what was my last marker?"})
		require(result["answer"] == "pong" && p.count() == 3)
		emitRow(measure{"case": "context", "trial": trial, "before": before, "history_marker": strings.Contains(string(raw), marker), "history_count": hist["count"], "restored_stm": n, "after": strings.Contains(p.lastBody(), marker)})
		ts.Close()
		restarted.Close()
	}
}
func TestProbeReplay(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	ts := httptest.NewServer(handler(r))
	defer ts.Close()
	for _, old := range []int{0, 20, 2050} {
		s := session(r, w)
		tx, e := r.MemoryStore.DB.Begin()
		check(e)
		q, e := tx.Prepare("INSERT INTO session_events(session_id,run_id,seq,ts,event_type,payload) VALUES(?,?,?,0,'thinking','{}')")
		check(e)
		for i := 1; i <= old; i++ {
			_, e = q.Exec(s.ID, "prior", i)
			check(e)
		}
		for i := 1; i <= 10; i++ {
			_, e = q.Exec(s.ID, "current", i)
			check(e)
		}
		check(q.Close())
		check(tx.Commit())
		var start int
		check(r.MemoryStore.DB.QueryRow("SELECT MIN(id) FROM session_events WHERE session_id=? AND run_id='current'", s.ID).Scan(&start))
		for trial := 1; trial <= 5; trial++ {
			c := dial(ts.URL, s.ID, "?resumeRunId=current&resumeEventsFrom=5")
			check(c.WriteJSON(measure{"type": "ping"}))
			got := []int{}
			for {
				f := readFrame(c)
				if f["type"] == "pong" {
					break
				}
				require(f["run_id"] == "current")
				got = append(got, int(f["seq"].(float64)))
			}
			c.Close()
			emitRow(measure{"case": "resume", "trial": trial, "prior": old, "first_db_id": start, "received": got})
		}
	}
}
func workers() int {
	buf := make([]byte, 2<<20)
	n := runtime.Stack(buf, true)
	require(n < len(buf))
	return strings.Count(string(buf[:n]), "memory.(*Manager).extractionWorker(")
}
func TestProbeParallel(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	for _, n := range []int{1, 2, 8} {
		for trial := 1; trial <= 5; trial++ {
			id := fmt.Sprintf("s%d-%d", n, trial)
			check(r.MemoryStore.InsertSession(id, w, ""))
			rr, e := app.NewRuntime(r.Config)
			check(e)
			time.Sleep(10 * time.Millisecond)
			start := workers()
			gate := make(chan struct{})
			out := make(chan *app.Session, n)
			for i := 0; i < n; i++ {
				go func() { <-gate; s, e := rr.RestoreSession(id, ""); check(e); out <- s }()
			}
			close(gate)
			set := map[*app.Session]bool{}
			for i := 0; i < n; i++ {
				set[<-out] = true
			}
			live := len(rr.SessionsSnapshot())
			rr.Close()
			time.Sleep(50 * time.Millisecond)
			left := workers() - start
			for s := range set {
				s.Memory.Close()
			}
			time.Sleep(20 * time.Millisecond)
			emitRow(measure{"case": "parallel_restore", "n": n, "trial": trial, "instances": len(set), "registered": live, "workers_after_close": left, "workers_after_cleanup": workers() - start})
		}
	}
}

type measuredProvider struct {
	base      llm.Provider
	group     int
	partial   strings.Builder
	callbacks int
	calls     int
	spent     time.Duration
}

func (p *measuredProvider) StreamChat(ctx context.Context, req llm.Request) (llm.StreamResult, error) {
	orig := req.OnToken
	require(orig != nil)
	p.calls++
	req.OnToken = func(s string, thinking bool) {
		p.callbacks++
		if p.group > 1 {
			p.partial.WriteString(s)
			if p.callbacks%p.group != 0 {
				return
			}
			s = p.partial.String()
			p.partial.Reset()
		}
		now := time.Now()
		orig(s, thinking)
		p.spent += time.Since(now)
	}
	return p.base.StreamChat(ctx, req)
}
func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
func TestProbeStream(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	db := r.MemoryStore.DB
	var journal, version string
	var sync int
	check(db.QueryRow("SELECT sqlite_version()").Scan(&version))
	check(db.QueryRow("PRAGMA journal_mode").Scan(&journal))
	check(db.QueryRow("PRAGMA synchronous").Scan(&sync))
	emitRow(measure{"case": "env", "sqlite": version, "journal": journal, "synchronous": sync, "procs": runtime.GOMAXPROCS(0)})
	expected := strings.Repeat("abcd", 1024)
	counts := []int{1, 128, 1024, 1024}
	groups := []int{1, 1, 1, 32}
	var services []string
	for _, n := range counts {
		part := expected[:len(expected)/n]
		data := strings.Repeat(fmt.Sprintf("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%q}}]}\n\n", part), n) + "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, data)
		}))
		defer srv.Close()
		services = append(services, srv.URL+"/v1")
	}
	for trial := -1; trial <= 20; trial++ {
		for j := range counts {
			i := (trial + 5 + j) % len(counts)
			s := session(r, w)
			c := s.Agent.Client
			c.BaseURL = services[i]
			p := &measuredProvider{base: c.Provider, group: groups[i]}
			c.Provider = p
			var stream strings.Builder
			start := time.Now()
			result := s.RunTurn(t.Context(), "text?", "stream", "", nil, func(kind string, m map[string]any) {
				if kind == "token" {
					stream.WriteString(m["content"].(string))
				}
			})
			wall := time.Since(start)
			require(result.Status == "finished" && result.Answer == expected && stream.String() == expected && p.calls == 1 && p.callbacks == counts[i])
			var rows, all int
			check(db.QueryRow("SELECT count(*),sum(event_type='token') FROM session_events WHERE session_id=?", s.ID).Scan(&all, &rows))
			if trial > 0 {
				emitRow(measure{"case": "stream", "trial": trial, "chunks": counts[i], "group": groups[i], "token_rows": rows, "total_rows": all, "ms": ms(wall), "callback_ms": ms(p.spent)})
			}
		}
	}
	for trial := 0; trial <= 10; trial++ {
		for _, kind := range []string{"token", "stream_token", "reasoning", "stream_reasoning"} {
			id := fmt.Sprintf("%d-%s", trial, kind)
			start := time.Now()
			for j := 1; j <= 256; j++ {
				check(r.MemoryStore.RecordEvent("audit", id, int64(j), kind, map[string]any{"content": "abcd", "tok_seq": j}, 0))
			}
			wall := time.Since(start)
			var rows int
			check(db.QueryRow("SELECT count(*) FROM session_events WHERE session_id='audit' AND run_id=?", id).Scan(&rows))
			if trial > 0 {
				emitRow(measure{"case": "store_event", "trial": trial, "kind": kind, "rows": rows, "ms": ms(wall)})
			}
		}
	}
}

func TestProbeHistory(t *testing.T) {
	for _, n := range []int{50, 500, 2000} {
		r, w, _, _ := newRuntime(t)
		s := session(r, w)
		h := handler(r)
		db := r.MemoryStore.DB
		tx, e := db.Begin()
		check(e)
		q, e := tx.Prepare("INSERT INTO conversation_messages(session_id,role,content,ts) VALUES(?,?,?,?)")
		check(e)
		for j := 1; j <= n; j++ {
			role, k := "user", 128
			if j%2 == 0 {
				role, k = "assistant", 1920
			}
			_, e = q.Exec(s.ID, role, fmt.Sprintf("%08d", j)+strings.Repeat("x", k-8), 1700000000+j)
			check(e)
		}
		check(q.Close())
		check(tx.Commit())
		_, e = s.Version.Commit("q", "a", n)
		check(e)
		methods := []string{"all", "count", "history0", "history50"}
		for trial := -1; trial <= 20; trial++ {
			for j := range methods {
				mode := methods[(trial+j+5)%len(methods)]
				reps := 1
				if mode == "count" {
					reps = 100
				}
				if mode == "all" {
					reps = 5
				}
				limit := 0
				if mode == "history50" {
					limit = 50
				}
				req := httptest.NewRequest("GET", fmt.Sprintf("/api/memory/short/history?session_id=%s&limit=%d", s.ID, limit), nil)
				rec := httptest.NewRecorder()
				var a, b runtime.MemStats
				runtime.ReadMemStats(&a)
				start := time.Now()
				for k := 0; k < reps; k++ {
					switch mode {
					case "count":
						var num int
						check(db.QueryRow("SELECT count(*) FROM conversation_messages WHERE session_id=?", s.ID).Scan(&num))
						require(num == n)
					case "all":
						rows, e := s.Version.AllMessages()
						check(e)
						require(len(rows) == n)
					default:
						h.ServeHTTP(rec, req)
					}
				}
				d := time.Since(start)
				runtime.ReadMemStats(&b)
				if strings.HasPrefix(mode, "history") {
					var v struct{ Messages []struct{ Content string } }
					require(rec.Code == 200)
					check(json.Unmarshal(rec.Body.Bytes(), &v))
					expect := n
					if limit > 0 {
						expect = limit
					}
					require(len(v.Messages) == expect && strings.HasPrefix(v.Messages[0].Content, fmt.Sprintf("%08d", n-expect+1)) && strings.HasPrefix(v.Messages[expect-1].Content, fmt.Sprintf("%08d", n)))
				}
				if trial > 0 {
					emitRow(measure{"case": "history", "mode": mode, "trial": trial, "n": n, "ms": ms(d) / float64(reps), "alloc_B": (b.TotalAlloc - a.TotalAlloc) / uint64(reps), "body_B": rec.Body.Len()})
				}
			}
		}
		r.Close()
	}
}
func TestProbeLookup(t *testing.T) {
	r, _, _, _ := newRuntime(t)
	st := r.MemoryStore
	db := st.DB
	check(st.RecordEvent("first", "old", -2, "run_recovery", map[string]any{"status": "finished"}, 0))
	direct := "SELECT payload FROM session_events WHERE run_id = ? AND event_type = 'run_recovery' ORDER BY id DESC LIMIT 1"
	scoped := "SELECT payload FROM session_events WHERE session_id=? AND run_id=? AND seq=-2 AND event_type='run_recovery'"
	prev := 0
	for _, n := range []int{1000, 100000, 300000} {
		_, e := db.Exec("WITH RECURSIVE nums(i) AS (SELECT ? UNION ALL SELECT i+1 FROM nums WHERE i<?) INSERT INTO session_events(session_id,run_id,seq,ts,event_type,payload) SELECT 'other','run_' || (i/1000),i%1000,i,'token',json_object('content','abcd','tok_seq',i%1000) FROM nums", prev+1, n)
		check(e)
		prev = n
		if n == 100000 {
			for _, sql := range []string{direct, scoped} {
				args := []any{"old"}
				if sql == scoped {
					args = []any{"first", "old"}
				}
				rows, e := db.Query("EXPLAIN QUERY PLAN "+sql, args...)
				check(e)
				for rows.Next() {
					var a, b, c int
					var line string
					check(rows.Scan(&a, &b, &c, &line))
					emitRow(measure{"case": "plan", "sql": sql, "plan": line})
				}
				check(rows.Err())
				check(rows.Close())
			}
		}
		for trial := -1; trial <= 20; trial++ {
			for j := 0; j < 2; j++ {
				fast := (trial+j)%2 == 0
				reps := 1
				if fast {
					reps = 50
				}
				start := time.Now()
				for k := 0; k < reps; k++ {
					var got map[string]any
					if fast {
						var raw string
						check(db.QueryRow(scoped, "first", "old").Scan(&raw))
						check(json.Unmarshal([]byte(raw), &got))
					} else {
						got = st.GetRunRecovery("old")
					}
					require(got["status"] == "finished")
				}
				d := time.Since(start)
				if trial > 0 {
					emitRow(measure{"case": "lookup", "trial": trial, "n": n, "scoped": fast, "ms": ms(d) / float64(reps)})
				}
			}
		}
	}
}
func TestProbeSearch(t *testing.T) {
	for _, n := range []int{100, 1000} {
		r, w, _, _ := newRuntime(t)
		st := r.MemoryStore
		db := st.DB
		tx, e := db.Begin()
		check(e)
		q, e := tx.Prepare("INSERT INTO conversation_messages(session_id,role,content,ts) VALUES(?,?,?,?)")
		check(e)
		for j := 1; j <= n; j++ {
			id := fmt.Sprintf("s%d", j)
			_, e = tx.Exec("INSERT INTO conversation_sessions(session_id,workspace_path,preview) VALUES(?,?,'preview')", id, w)
			check(e)
			user, answer := "request "+strings.Repeat("p", 120), "article "+strings.Repeat("q", 1912)
			for k := 0; k < 10; k++ {
				_, e = q.Exec(id, "user", user, 2*k)
				check(e)
				_, e = q.Exec(id, "assistant", answer, 2*k+1)
				check(e)
				_, e = tx.Exec("INSERT INTO conversation_checkpoints(id,session_id,question,answer,message_count) VALUES(?,?,?,?,?)", fmt.Sprintf("%s_%d", id, k), id, user, answer, 2*k+2)
				check(e)
			}
		}
		check(q.Close())
		check(tx.Commit())
		for trial := -1; trial <= 15; trial++ {
			for _, mode := range []string{"idle", "empty", "miss", "blocked"} {
				var wait time.Duration
				done := make(chan bool, 1)
				start := time.Now()
				switch mode {
				case "idle", "blocked":
					if mode == "blocked" {
						go func() {
							data, _, e := r.RecentSessions(50, 0, "unfindable")
							check(e)
							require(len(data) == 0)
							done <- true
						}()
						for db.Stats().InUse == 0 {
							select {
							case <-done:
								panic("missed start")
							default:
								runtime.Gosched()
							}
						}
						time.Sleep(time.Millisecond)
					}
					a := db.Stats()
					start = time.Now()
					present, e := st.SessionExists("s1")
					check(e)
					require(present)
					wait = db.Stats().WaitDuration - a.WaitDuration
				default:
					query := ""
					if mode == "miss" {
						query = "unfindable"
					}
					results, _, e := r.RecentSessions(50, 0, query)
					check(e)
					require((mode == "empty" && len(results) == 50) || (mode == "miss" && len(results) == 0))
				}
				d := time.Since(start)
				if mode == "blocked" {
					<-done
				}
				if trial > 0 {
					emitRow(measure{"case": "search", "trial": trial, "n": n, "mode": mode, "ms": ms(d), "conn_wait_ms": ms(wait)})
				}
			}
		}
		r.Close()
	}
}

func TestProbePaced(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	const n = 64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		start := time.Now()
		for i := 0; i < n; i++ {
			time.Sleep(time.Until(start.Add(time.Duration(i) * 20 * time.Millisecond)))
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"abcd\"}}]}\n\n")
			w.(http.Flusher).Flush()
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	for trial := 0; trial <= 6; trial++ {
		for j := 0; j < 2; j++ {
			size := []int{1, 32}[(trial+j)%2]
			s := session(r, w)
			c := s.Agent.Client
			c.BaseURL = srv.URL + "/v1"
			p := &measuredProvider{base: c.Provider, group: size}
			c.Provider = p
			var first time.Duration
			var stream strings.Builder
			start := time.Now()
			result := s.RunTurn(t.Context(), "text?", "paced", "", nil, func(kind string, m map[string]any) {
				if kind == "token" {
					if stream.Len() == 0 {
						first = time.Since(start)
					}
					stream.WriteString(m["content"].(string))
				}
			})
			wall := time.Since(start)
			require(result.Status == "finished" && result.Answer == strings.Repeat("abcd", n) && stream.String() == result.Answer && p.calls == 1 && p.callbacks == n)
			if trial > 0 {
				emitRow(measure{"case": "paced", "trial": trial, "group": size, "ms": ms(wall), "first_ms": ms(first), "callback_ms": ms(p.spent)})
			}
		}
	}
}
func TestProbeUndo(t *testing.T) {
	for trial := 1; trial <= 3; trial++ {
		r, w, _, p := newRuntime(t)
		s := session(r, w)
		ts := httptest.NewServer(handler(r))
		for i := 1; i <= 31; i++ {
			user := fmt.Sprintf("question_%02d", i)
			answer := fmt.Sprintf("answer_%02d", i)
			check(s.Version.AppendMessage("user", user))
			check(s.Version.AppendMessage("assistant", answer))
			_, e := s.Version.Commit(user, answer, i*2)
			check(e)
		}
		saved := request(ts.URL+"/api/version/undo?session_id="+s.ID, measure{})
		require(saved["status"] == "undone")
		stm := s.Memory.ShortTerm.All()
		visible, e := s.Version.GetMessages(50)
		check(e)
		require(len(visible) == 50 && len(stm) == 50)
		answer := request(ts.URL+"/api/chat", measure{"session_id": s.ID, "content": "continue?", "client_message_id": "branch"})
		require(answer["answer"] == "pong")
		body := p.lastBody()
		all, e := s.Version.AllMessages()
		check(e)
		head, ok := s.Version.HeadMessageCount()
		require(ok)
		emitRow(measure{"case": "undo", "trial": trial, "visible_first": visible[0]["content"], "visible_last": visible[49]["content"], "stm_first": stm[0].Content, "stm_last": stm[49].Content, "request_has_25": strings.Contains(body, "question_25"), "request_has_30": strings.Contains(body, "question_30"), "request_has_31": strings.Contains(body, "question_31"), "branch_head_count": head, "physical_count": len(all)})
		ts.Close()
		r.Close()
	}
}

func TestProbeBranch(t *testing.T) {
	for trial := 1; trial <= 5; trial++ {
		r, w, _, _ := newRuntime(t)
		s := session(r, w)
		ts := httptest.NewServer(handler(r))
		turn := func(label string) {
			result := request(ts.URL+"/api/chat", measure{"session_id": s.ID, "content": label + "?", "client_message_id": label})
			require(result["status"] == "finished" && result["answer"] == "pong")
		}
		undo := func() {
			require(request(ts.URL+"/api/version/undo?session_id="+s.ID, measure{})["status"] == "undone")
		}
		history := func() []string {
			data := request(ts.URL+"/api/memory/short/history?session_id="+s.ID+"&limit=0", nil)
			var users []string
			for _, item := range data["messages"].([]any) {
				msg := item.(map[string]any)
				if msg["role"] == "user" {
					users = append(users, msg["content"].(string))
				}
			}
			return users
		}
		turn("A")
		turn("B")
		undo()
		first := history()
		turn("C")
		n, ok := s.Version.HeadMessageCount()
		require(ok)
		rows, e := s.Version.AllMessages()
		check(e)
		turn("D")
		before := history()
		undo()
		emitRow(measure{"case": "branch", "trial": trial, "first_undo": first, "after_C_head": n, "after_C_rows": len(rows), "before_second_undo": before, "after_second_undo": history(), "head_question": s.Version.Status()["head"].(map[string]any)["question"]})
		ts.Close()
		r.Close()
	}
}
```

</details>

<details>
<summary>React 组件测量程序</summary>

```javascript
const path = require("node:path")
const assert = require("node:assert/strict")
const dep = require("node:module").createRequire(path.resolve("package.json"))
const { JSDOM } = dep("jsdom")
const dom = new JSDOM("<main></main>", {pretendToBeVisual:true,url:"http://localhost/"})
for (const k of ["window","document","Node","Element","HTMLElement","SVGElement","getComputedStyle","requestAnimationFrame","cancelAnimationFrame"]) global[k] = dom.window[k]
const out = dep("esbuild").buildSync({
 stdin:{contents:'export { default as Bubble } from "./src/components/chat/MessageBubble"; export {transformHistoryMessages as transform} from "./src/utils/historyTransform"; export {createRoot} from "react-dom/client"; export {flushSync} from "react-dom"; export {createElement as h} from "react"', resolveDir:process.cwd(),loader:"tsx"},
 platform:"browser",format:"cjs",write:false,bundle:true,define:{"process.env.NODE_ENV":'"production"'},jsx:"automatic",minify:true
})
const mod={exports:{}}
new Function("module","exports",out.outputFiles[0].text)(mod,mod.exports)
const {Bubble,transform,h,createRoot,flushSync}=mod.exports
const raw=Array.from({length:2000},(_,i)=>({role:i%2?"assistant":"user",content:String(i+1).padStart(8,"0")+"x".repeat(i%2?1912:120),ts:1700000001+i}))
const json=Object.fromEntries([50,500,2000].map(n=>[n,JSON.stringify(raw.slice(-n))]))
const host=document.querySelector("main")
const ms=x=>Math.round(x*1000)/1000
for(let trial=-1;trial<=12;trial++){
 for (let j=0;j<3;j++){
  const n=[50,500,2000][(trial+3+j)%3]
  const root=createRoot(host)
  const t=performance.now()
  const messages=transform(JSON.parse(json[n]))
  const animatedIds = new Set(messages.map(m=>m.id))
  const split=performance.now()
  flushSync(()=>root.render(messages.map(msg=>h(Bubble,{key:msg.id,animatedIds,msg}))))
  const end=performance.now()
  assert.equal(host.children.length,n)
  assert.equal(messages.at(-1).content,raw.at(-1).content)
  if(trial>0)console.log("PROBE",JSON.stringify({case:"dom",trial,n,ms:ms(end-t),transform_ms:ms(split-t),mount_ms:ms(end-split),descendants:host.querySelectorAll("*").length,assistant_as_system:messages.filter(m=>m.role==="system").length}))
  root.unmount()
 }
}
dom.window.close()
process.exitCode=0
```

</details>

## 5. 修复与复测

2026-12-13 的追加记录。前四节和原始 1,408 行数据描述基线，以下记录实际落地的改动。基线为 `e73b89c495f48f236d37b0d4d6daa3ab934babe8`。修复位于该提交之上的本地工作区，未生成提交或发布版本。未改变表结构，未清理用户数据库或缓存。

### 5.1 提交去重与恢复回执

**故障与原因。** 原 HTTP 路径依赖内存回执，WebSocket 预先领取运行编号却忽略是否首次创建。五组重复提交中，首次、重复、重启后累计模型调用数分别为 HTTP 的 1、1、2 和 WebSocket 的 1、2、3。

**改动。** `go/internal/app/submission.go` 在会话锁内统一核对正文、附件、忙状态和持久回执。新请求通过 `go/internal/store/timeline.go` 按会话与提交 ID 派生运行编号，并由数据库唯一约束决定是否取得执行权。已完成请求返回原结果，运行中请求返回当前状态，冲突或忙时拒绝。历史回执存在但找不到结果时返回中断和人工核实提示，避免自动重做外部操作。

**验证。** `duplicate` 每种通道五组，修复后各组均为 1、1、1，前两次请求只产生两条消息和一个检查点。`go/integration/submission_retry_test.go` 覆盖跨通道、并发、重启、拒绝后重试和未完成回执。`tool_retry_test.go` 用本地计数器模拟有副作用的工具，一次工具调用需要两次模型响应，原请求、同 ID 重试和重启再试后总数仍为一次工具、两次模型响应。进程在外部服务完成动作后意外退出时，本地回执不能证明外部动作结果。

### 5.2 取消只作用于匹配的运行

**复现。** 连接 A 在运行，连接 B 的提交因忙被拒绝，随后 B 按自己的提交 ID 取消。旧逻辑忽略提交 ID，A 会被中断。刚发送就取消还可抢在受理前执行。仅观察的连接发送无 ID 取消也曾返回匹配成功。

**改动与验证。** `go/internal/server/ws.go` 按连接消息顺序完成受理，执行阶段保持异步。`app/runtime.go` 在同一把会话锁内检查运行 ID 和提交 ID。旧客户端无 ID 取消只能匹配该连接上次发送的提交。HTTP 按提交取消也共用匹配逻辑。桌面 `SessionManager.tsx` 忽略未匹配的取消通知。`submission_cancel_test.go` 验证匹配、错配、其他会话、仅观察连接、受理前紧跟取消等情形。拒绝时保留原任务，有效取消以中断收尾。

### 5.3 会话实例、重启上下文与关停

**复现。** 重启后历史四条，短期记忆零条，五次追问请求均丢失标记。八个并发恢复请求在五组试验中每组构建八份对象，关停后各留七个提取协程。

**改动。** `app/runtime.go` 按会话 ID 共享正在进行的初始化，加载可见历史后再发布会话。初始化失败释放资源，允许重试。被移除的旧实例不能再次提交。关闭前停止受理、取消运行并等候保存结束。`app/confirm.go` 在运行取消时退出确认等待。

**验证。** `context` 五组均恢复四条，追问请求均含标记。`parallel_restore` 对 1、2、8 路并发各测五次，每次一个实例，关闭后提取协程增量为零。`session_restore_concurrency_test.go` 加测 16 路和失败重试。`active_recovery_test.go` 排除上一轮答案进入新回执。`shutdown_stream_test.go` 重开临时库验证关停前的末片及中断状态。

### 5.4 版本事务、撤销和历史计数

**故障与原因。** 旧逻辑在清理分支前读取全部消息计数，历史快照又从开头取消息。31 轮撤销一轮后，模型取到第 1–25 轮，界面显示第 6–30 轮。在 A、B、撤销、C、D、撤销序列中，C 检查点计数为 6，实际仅 4 条，撤销后仍有 D。

**改动。** `go/internal/store/version.go` 的 `SaveTurn` 在同一事务中裁剪旧分支、追加问答、按会话计数、保存检查点、恢复结果和统计，并更新预览及重做栈。`app/recovery.go` 的失败重试复用相同路径。启动、撤销、重做和跳转共用当前检查点内最近 50 条的窗口。预览随检查点切换，重置同时清空。运行时禁止改动历史，HTTP 返回 409，终端的撤销、重做和重置也检查会话状态。

**验证。** 三组 `undo` 均取第 6–30 轮，追问包含第 30 轮且排除第 31 轮，新分支头计数与物理行数均为 62。五组 `branch` 的 C 均为 4 条，撤销 D 后只显示 A、C。`history_consistency_test.go` 和 `version_atomic_test.go` 注入检查点及 head 写入失败，验证回滚、重试不重复追加和预览切换。`tui_test.go` 验证执行中重置不会清空终端。保留旧检查点供搜索，不批量改写历史数据库。旧库中已经失真的计数或损坏的旧式快照没有做数据修复。

### 5.5 续传游标、活动运行和回放

**复现。** 旧实现用运行内序号比较全局行号，并在筛选运行之前限制总行数。旧事件为 0、20、2,050 条时从第 5 条后续传，基线分别收到 5、10、0 条。另一个实测用例在第 64 片后重连，原任务结束前再发第 65 片，原来只收到第 64 片，等待两秒超时。

**改动。** `store/timeline.go` 按会话、运行和序号筛选，每页 256 条，保留原 HTTP 行号游标。`app/runtime.go` 给实时事件附上受理得到的运行 ID，`app/recovery.go` 负责回放时还原工具事件。WebSocket 先捕获目标运行的完成通知，先发已提交事件，再在运行结束后从最后一个序号补发剩余事件和终态。单次写入设五秒上限，连接失败时中止原任务。桌面按运行去重，避免过期恢复帧结束新任务。

**验证。** `resume` 三种旧事件数量各五组，均仅收到 6–10。另测 2,052 个事件、首片前、跨页、接近末尾及末尾游标，覆盖工具名称和 ID。`active_resume_test.go` 验证正常结束和取消两条路径，均先收到 64、可正常 ping，再收到 65 和终态，注入写超时后仍能读回已生成片段。原连接断开仍会取消任务，重连提供回放和恢复，没有接管模型执行。

### 5.6 流式推送与批量落盘

**故障与原因。** 实际回调名称为 `token` 和 `reasoning`，旧代码每片一次独立写入。在发送前合并回调会拖慢首段。

**改动与验证。** `store/run_journal.go` 先由运行时逐片发出实时事件，后台按 64 条、累计 64 KiB 负载、40 ms 或非流式事件触发写入。缓冲队列容量 128 条，队列满时生产者等待。关停、取消和正常结束都等待写完尾批。写入异常通过 `timeline_error` 呈现，仍尝试独立保存答案。各轮 1,024 片突发场景的 20 个样本均保留 1,024 条正文行。`stream_events_test.go` 对 139 片逐一核对顺序与内容，覆盖取消和故障注入。`run_journal_test.go` 验证只收到一片时也会落库。异常强杀时尚在队列和当前批次内的事件可能丢失，40 ms 是触发阈值，磁盘阻塞时不构成丢失时间上限。

### 5.7 旧任务查询与搜索隔离

**故障与原因。** 基线仅按运行 ID 查旧任务，SQLite 倒查事件表。历史搜索与普通操作共用一个连接，还为缺预览的每个会话分别查找及回写。

**改动。** 已知会话 ID 的回执和最新任务路径使用 `SessionRunRecovery`，按会话、运行和 `seq=-2` 点查。只知道运行 ID 的兼容接口沿现有索引枚举不同会话，再逐会话点查并取最新结果。30 万条后续事件的用例只涉及两个会话，查询计划已从 `SCAN session_events` 变为按会话索引和唯一索引查找，仍有临时排序。会话数量很大时，耗时会随参与的会话数增长，不能据此推断任意库都能达到表中耗时。

`store/store.go` 给文件库增加独立的单连接只读查询通道，保留原写连接和内存库行为。`store/sessions.go` 在一次查询中取分页和缺失预览，避免逐行回写。`desktop/src/components/layout/Sidebar.tsx` 终止过期请求，Go 传播请求取消信号。初版 LIKE 在正文的 NUL 字节之后漏匹配，消息、问题、答案和预览四个用例均复现。最终按字节做字面子串匹配，只有查询含 ASCII 字母时才折叠大小写。保留中文、百分号、下划线、反斜杠等字面匹配以及旧分支的可搜索性。

**验证。** `search_isolation_test.go` 验证主连接被事务持有时仍能查、只读设置、取消、内存库和特殊字符。1,000 会话下连接等待中位数从 133.612 ms 降至计时精度以下。英文无命中搜索仍需扫描正文，单次耗时未见稳定的大幅下降。最终实现的耗时与曾经漏匹配的 LIKE 方案分开记录。

### 5.8 长历史、首屏合并与重试

**改动。** `store/version.go` 在同一读事务中找出当前检查点之后的第一条隐藏消息，再按会话与排他性 `before_id` 游标反向取一页并还原时间顺序。`server/routes_misc.go` 返回字符串消息 ID、`has_more` 和下一页游标，非法游标返回 400，`limit=0` 仍可读全部可见历史。

`desktop/src/pages/ChatPage.tsx` 首次加载最近 50 条，向前加载时保持滚动位置。首屏失败提供重试，早页失败保留游标，切换会话取消旧请求。`SessionManager.tsx` 区分实时流和已加载历史，避免第一条实时消息先到导致整页丢失。`historyTransform.ts` 通过持久 ID 去重，跨页保留待关联的表情和工具顺序，按秒转换服务端时间。带数据库 ID 的普通助手答案按回答呈现，无 ID 的旧格式保持原展示。回执恢复时避免重复插入已落库或已撤销的答案。

**验证。** `history_page_test.go` 覆盖交错写入、撤销后追加和跨页边界。桌面 `chat-attachments.test.tsx`、`history-transform.test.ts` 和 `recovery-transport.test.ts` 覆盖首屏实时消息及步骤先到、回执先到、表情跨页、重试、切换、迟到的终态和重复尾片。历史行尚无运行 ID，本地实时消息与落库消息的重叠依靠本地提交标记、可靠时间、问题及已知答案判断。同一毫秒内内容完全相同的两轮仍可能难以区分。连续翻页后页面会保留已加载内容，未实现列表虚拟化。

### 5.9 Hook 超时与 Windows 受限令牌

**Hook。** 旧实现超时后可能留下子进程继续写文件。`go/internal/hooks/process_windows.go` 挂起启动、加入作业对象后恢复，超时终止整个作业，关闭句柄时清理。`process_unix.go` 用进程组发出终止信号。`hooks.go` 在超时清理后最多等待两秒回收。Windows 上 `TestHookTimeoutReapsDescendants` 先确认子进程确实启动，350 ms 超时后再等一秒，未出现延迟写入文件。原超时记录测试也通过。

**Windows。** 当前宿主附加限制数量为零。为复现旧环境，`go/internal/tools/token_inheritance_windows_test.go` 在临时子进程内构造五项限制。用测试覆盖文件将 `shell_native_windows.go` 单独换回基线实现，创建受限令牌报参数错误。修复沿用父进程限制 SID，按 [Microsoft 对 CreateRestrictedToken 的定义](https://learn.microsoft.com/en-us/windows/win32/api/securitybaseapi/nf-securitybaseapi-createrestrictedtoken) 将传入的限制属性清零。首次扩展竞态检查发现空列表返回的缓冲区可能只有计数头，直接转完整结构触发 `checkptr`。改为先检查数量和缓冲区边界，仅对实际存在的项建立切片，截断输入返回错误。

**验证。** 两类环境分别验证父子限制集合 0→0、5→5，低完整性和用户 SID 仅用于拒绝仍然生效。临时工作区内可写，尝试在外部测试目录写文件及读取仅允许原用户访问的测试文件均被拒绝。测试覆盖正常超时及注入终止失败两条路径。没有改动个人文件权限，没有绕过失败处理。该验证只覆盖所列场景，未审计所有 Windows 访问控制配置。密钥文件的仓库根路径通过 `rtk git check-ignore -v -- .tmp/agnes_api.txt` 验证，未读取或存入测量数据。

### 5.10 复测数值

在同一台 Windows x64 主机使用上文所列 Go 1.26.0、SQLite 3.54.1、WAL、同步级别 2、GOMAXPROCS 16、Node 24.15.0 和生产模式 React。每格为中位数，单位 ms，括号内是每个条件的样本数。除特别注明外均为真实业务代码、临时文件库、合成内容及本机回环模型。重测包含一次导出基线和三轮工作区数据。第一轮与开发验证交叠，第二轮停止并行测试，第三轮在修正 Go 包依赖及实时事件运行 ID 后独立执行，作为最终结果。各轮没有剔除慢样本。

| 条件 | 基线 | 修复第 1 轮 | 修复第 2 轮 | 最终 | 最终 P95 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1,024 片突发，整轮（20） | 564.716 | 23.116 | 18.094 | 18.014 | 25.596 |
| 同上，回调累计（20） | 548.940 | 12.209 | 10.821 | 9.908 | 16.516 |
| 每秒 50 片，首段（6） | 4.724 | 3.266 | 2.699 | 2.934 | 3.793 |
| 每秒 50 片，64 片整轮（6） | 1,269.031 | 1,266.050 | 1,265.768 | 1,266.007 | 1,267.327 |
| 30 万后续事件，按旧运行 ID 查询（20） | 51.560 | 0.0335 | 0.0332 | 0.0325 | 0.0454 |
| 1,000 会话，英文无命中（15） | 134.626 | 200.222 | 127.905 | 132.290 | 152.145 |
| 1,000 会话，中文无命中（15） | 135.204 | 161.094 | 108.288 | 112.286 | 152.732 |
| 搜索时普通查询等待连接（15） | 133.612 | 0 | 0 | 0 | 0 |
| 2,000 条历史，HTTP 全部（20） | 26.599 | 12.621 | 11.686 | 10.489 | 11.373 |
| 2,000 条历史，HTTP 最近 50 条（20） | 8.079 | 0.592 | 0.575 | 0.542 | 1.310 |
| jsdom 按各版本实际首屏挂载（12） | 295.817 | 13.689 | 11.044 | 9.678 | 13.356 |

- 同一份 4,096 字节正文，突发整轮之比约 31.3 倍。固定节奏下整轮变化不足 1%。回调耗时含映射、收集及队列等待。首段从运行时发起至首次回调，不含桌面绘制。未重发付费模型请求，未把上次会话中提到的模型结果计入复测。
- 旧运行查询最终每样本执行 50 次取均值，基线每样本一次。已知会话时的 SQL 点查对照为 0.0106 ms。2,000 条消息的全取后求长度为 5.204 ms、约 3.21 MB 分配，直接计数为 0.0754 ms、692 B 分配。后者是相同 SQL 的隔离测量，不能视为整个提交事务耗时。
- 首屏从返回全部 2,143,064 B 降至 54,272 B，分配中位数从 11,159,032 B 降至 332,680 B。jsdom 首屏后代元素由 14,000 降至 275。最终版将助手回答按完整回答渲染，若强制一次挂载全部 2,000 条，耗时中位数为 506.191 ms，高于旧版的折叠展示。组件测量不含 Electron 的实际布局和绘制，不能相加推算用户等待时长。
- 数值 0 表示当前采样记录为零，不能证明操作绝对无耗时。最终值用于描述这些数据量和硬件条件，未做生产数据库、长期内存或真实账单推断。

### 5.11 原始数据和复现方法

[追加原始数据](./2026-12-13-architecture-performance-followup.jsonl) 共 2,963 行。`phase=before, round=1` 为 734 行基线，`phase=after, round=1/2/3` 为三轮各 743 行。每轮有 731 条测量或功能观察、1 条环境记录，以及基线 2 条或修复后 11 条查询计划。五类正确性场景和长窗口撤销合计每轮 53 条，三轮修复结果逐项相同。保留每轮所有原始样本。原 [1,408 行初始数据](./2026-12-13-architecture-performance.jsonl) 未覆盖。

[复测程序](./2026-12-13-architecture-performance-replay.py) 复用前文的 Go 和 React 测量程序。增加中文查询、读取独立查询连接状态、按版本使用实际的恢复查询计划，以及修复后带消息 ID 的桌面数据。每个条件的预热、轮换和统计方式同前文。基线从 Git 导出到新临时目录，工作区轮次使用当前代码，不切换分支。使用已安装的桌面依赖和本地 Go 缓存，在仓库根目录分别执行以下命令。

```powershell
rtk proxy python -X utf8 log/2026-12-13-architecture-performance-replay.py before
rtk proxy python -X utf8 log/2026-12-13-architecture-performance-replay.py after
```

每次命令打印独立目录，原始输出为 `go.txt`、`desktop.txt` 和 `measurements.jsonl`。归档时按每种 phase 的先后加上 round。当前代码复现最终轮次，开发中间状态未提交。早期独立导出试运行曾因 esbuild 未找到导出目录以外的 React 依赖而中断，复测程序已显式传递依赖目录。主表只采用以上程序完整执行的轮次。

### 5.12 验证和边界

- 最终源码为 `e73b89c` 加工作区改动。对 `go/` 与 `desktop/src/` 内 Git 跟踪和新增的非忽略文件，按仓库相对路径排序，依次拼接路径 UTF-8、零字节和每个文件的 32 字节 SHA-256，再计算 SHA-256，结果为 `edfdefd5fe3d834b67ac4764b4e0375552524e67990493cc6111e65b897fca27`。与最终通过测试的临时副本逐文件比较，无源码差异。
- 针对前次本地缓存权限干扰，在新临时目录按 `rtk proxy git ls-files -co --exclude-standard -z` 列表复制当前源码和非忽略的新增文件，不包含本地缓存、密钥或个人数据库。在副本的 `go/` 下运行 `rtk proxy go test -json -count=1 -timeout=5m ./...`。第一次检查发现 WebSocket 层直接引入存储包，违反既有导入矩阵。将运行 ID 交由受理层生成并随事件传递，回放转换收回应用层，未更改检查规则。最终 23 个有测试的包均通过，4 个包无测试。按顶层测试统计 615 通过、6 跳过、0 失败。跳过项为 4 个需要 Windows 符号链接权限的用例、1 个 Unix 专用命令测试和 1 个由父用例调用的 MCP 帮助进程入口。
- 工作区 `go/` 下运行 `rtk proxy go test -json -count=1 -timeout=5m -race ./internal/app ./internal/store ./internal/server ./internal/tools ./internal/hooks ./internal/cli ./integration`，7 个包通过，顶层 286 通过、1 个辅助进程入口跳过。`rtk proxy go vet ./...` 通过。设置 `GOOS=linux`、`CGO_ENABLED=0` 后用 `rtk proxy go test -c -o "$env:TEMP\hooks-linux.test" ./internal/hooks` 交叉编译通过，未在 Linux 运行。受限父进程和超时清理可在 Windows 用 `rtk proxy go test -race -count=1 -v -run 'Test(SandboxWithRestrictedParent|Restricted.*|WindowsNative.*|ShellExecNative.*|HookTimeout.*)' ./internal/tools ./internal/hooks` 单独核验。
- `desktop/` 运行 `rtk proxy npm test`，47 个文件共 287 项通过。`rtk proxy node node_modules/typescript/bin/tsc --noEmit` 通过。未运行打包后的 Electron 端到端测试。工作区 `rtk proxy git diff --check` 通过，Git 提示部分文件将在下次写入时采用 CRLF。
- 没有自动提交、推送或数据库迁移。保留原工作区内已有改动和审计数据，不以清空本地缓存来改变检查结果。
