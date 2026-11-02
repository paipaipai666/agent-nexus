# TUI 原始数据展示与整段输出调查

日期：2026-11-02。基线：`987833e2cc9e9a18eed47b85f844e7494f9d3f85`，调查开始时工作区干净。本轮没有修改生产代码、测试或实际用户配置；仅增加本记录和 `log/2026-11-02-tui-audit/` 下的调查材料。

## 结论与用户症状

用户最初描述流式输出不流畅，随后明确为“很多东西一股脑全部输出，没有流式”，并非界面掉帧。本轮确认了与该描述完全一致的缓冲行为，而且不依赖输出长度。

主因是 Agent 层的协议过滤器过度缓冲。原生工具模式下，回答只要出现第一个反引号、半角或全角左花括号，`ResponseOutput.feed()` 就把 `buffered` 永久置为真，不再发布该轮后续文本。直到模型完整返回，`finish()` 才一次性补发。代码块、行内代码和业务 JSON 都会触发；JSON_MODE、PROMPT_JSON 则从创建过滤器时就全部缓存。

来源是 `8b461fa1179e2a6753f1cfc7cd78c2b39c572197` 的协议过滤改动。该改动解决控制对象混入正文的问题，但把所有含上述符号的正文都当作待判定协议。不能简单去掉过滤，否则会恢复 `thought/tool/params` 泄露到聊天正文的问题。

## 主因的代码与实测证据

- `agentnexus/agents/output_stream.py:38–46`：遇到 `{`、`｛` 或反引号后设置 `buffered=True`；后续 `feed()` 恒返回空字符串，没有解除缓冲的分支。
- `agentnexus/agents/output_stream.py:48–53`：仅在 `finish()` 发布协议解码后的完整答案，或普通正文中尚未发布的剩余部分。
- `agentnexus/agents/re_act_agent.py:522`：所有非 NATIVE_TOOLS 策略从一开始就 `buffered=True`。
- `agentnexus/agents/re_act_agent.py:547–554, 631–647`：先同步完成 `call_llm()`，解释响应，再调用 `finish()` 和发出剩余的 STREAM_TOKEN。
- `agentnexus/core/providers/openai_provider.py:140, 185–214`：请求明确启用 `stream=True`，收到内容就调用 on_token。这里的实现并未统一关闭流式。

`upstream_probe.py` 驱动真实 ReActAgent，使用受控离线模型，每字符调用一次 on_token，间隔 5ms。6 种工作负载，每种 3 次，共 18 次。以下片段数量在各次重复中一致，延迟为该机器上的模拟结果，不能当作远程模型延迟。

| 场景 | 模型输入片段数 | 对外可见片段数 | 模型返回前已显示 | 结果 |
| --- | ---: | ---: | --- | --- |
| 原生普通文字 | 19 | 19 | 全部 19 字 | 持续流式 |
| 原生行内代码 | 27 | 5 | 只有反引号前的“请查看 ”，共 4 字 | 后面 23 字等结束后一起出现 |
| 原生代码块开头 | 38 | 1 | 0 字 | 整段输出 |
| 原生业务 JSON | 34 | 1 | 0 字 | 整段输出 |
| JSON_MODE 的 answer | 30 | 1 | 0 字 | 解码后 16 字一起出现 |
| PROMPT_JSON 的 answer | 30 | 1 | 0 字 | 解码后 16 字一起出现 |

另做 3 个真实 Textual 应用的端到端检查。模型产生约一半内容后主动等待，给 UI 150ms 刷新时间，然后检查可见回答。普通文字已显示“这是一段普通回答，应”；代码块和 JSON 模式都没有任何 assistant 消息。解除等待后，最终内容均完整且正确。记录在 `upstream-tui.json`。这证明问题发生在模型回调到公开事件之间，UI 收不到尚被缓冲的文字。

## 原始数据和缺少展示处理的清单

下列位置均为基线行号。P1 表示主要使用问题，P2 表示展示或理解上的明显障碍，P3 表示进一步统一的细节。没有发现需要列为 P0 的问题。

| 优先级 | 位置 | 当前展示与影响 | 建议 |
| --- | --- | --- | --- |
| P1 | `tui/screens/chat.py:735–764` | 所有通用命令结果先 `json.dumps(..., indent=2, default=str)`，再直接送入 system 消息或 RecordScreen。实际 `/plan status` 显示 `{"plan_mode": false}`，`/think` 显示 `{"thinking_effort": null}`，空 `/todo` 显示 `[]`。内容字段中的换行也成为 JSON 转义文字。 | 按命令及动作提供用户摘要、列表或正文展示，原始对象单独保留以供检查。 |
| P1 | `services/chat.py:1204–1214` → `tui/execution.py:233–248` | 结构化工具结果在服务层成为 `str(dict)`。TUI 又先 `str()`，再调用只接受 dict 的 `extract_diff_parts()` 与 `summarize_tool_result()`。彩色 diff 分支无法命中这条实时路径，用户看到 Python 字典、`message/preview/text` 和转义换行。已用真实 ChatService 的 file_write 结果复现。 | 保留结构化展示所需字段，明确原始文本和展示对象的契约；实时、历史、全文共用结果展示逻辑。 |
| P2 | `tui/widgets/message.py:109–124`；`tui/execution.py:207–209` | 思考内容一直用 Text；流式正文也用 Text，到结束才换成 Markdown。粗体、标题、反引号、列表和链接在过程中作为原始标记显示，结束时样式和高度突然变化。 | 思考和回答采用适合流式的 Markdown 展示；保留按帧合并，避免每 token 全量重解析。 |
| P2 | `tui/execution.py:236–248`；`tools/result_format.py:10–35,128–154` | 只有 web_search、web_fetch、file_read、subagent_run 有专用文本处理。其他工具、MCP 结果直接走字符串兜底；长输出没有统一预览上限、类型识别或代码语法展示。subagent_run 的专用格式仍包含 `role=... status=... steps=...` 和 `tools/answer` 等内部字段。 | 为文件、搜索、命令、结构化对象、子任务定义展示类型，并保留可展开的全文。 |
| P2 | `tui/execution.py:221–225`；`tui/widgets/message.py:161–172` | 工具摘要仅从 path/file_path/query/url/namespace 中选一个字段。shell_exec 的 command 不在其中，实际标题只有“运行命令 · 5ms”，没有执行命令。工具完成后标题也没有成功或失败状态，错误藏在展开内容中。 | 工具标题显示操作对象、成功或失败、耗时；命令结果区分退出码、stdout、stderr。 |
| P2 | `tui/execution.py:273–289`；`tui/widgets/collaboration.py:16` | 子代理聊天通知直接拼接 kind、delivery、ID；部分时间线直接显示原始 state/status。current_tool 直接显示内部工具名。Inspector 中已有部分中文映射，主聊天和通知没有共用。 | 复用状态、消息类型和工具名称的统一标签；把 ID 放在详情。 |
| P2 | `tui/screens/inspector.py:106,149–162,227,244` | 待办直接显示 `item.status`；任务正文、问题、结果进入普通 TextArea，Markdown 不解析；回执通知直接显示 delivery。执行记录整包 JSON，恢复状态、检查点、子任务混在一起。 | 任务与消息按语义分段；状态统一显示；执行记录先给摘要并允许查看原始对象。 |
| P2 | `tui/screens/chat.py:348–388` | 恢复历史时，工具结果直接 `add_tool_call(tool_name, tool_result)`，跳过实时路径的 condense 和 diff 处理。读取文件本轮只显示元信息，恢复后可能展示全部原始源码行；仍使用 Action/Observation 字符串反解析工具名。 | 实时和历史使用同一个展示模型；不依赖展示字符串反推结构。 |
| P2 | `tui/execution.py:262–263,303–307`；`tui/screens/chat.py:771–776` | 降级、重试、任务错误优先显示原始 reason/error/枚举名或异常字符串，缺少统一的解释和下一步操作。部分保存失败提示已经有人类可读说明，可以沿用。 | 区分用户摘要、操作建议和可展开的原始错误。 |
| P3 | `tui/screens/interactions.py:277–280`；`tui/widgets/message.py:187–190` | “全文”统一是纯 TextArea，工具名也使用内部名称。保留可选择、复制的原始文本本身合理，但它目前也承担了默认结果阅读页，缺少可读视图。 | 原始全文保留为检查入口，为普通阅读提供格式化视图。 |
| P3 | `tui/widgets/message.py:53,67`；`tui/execution.py:186,300` | Markdown 的代码主题固定为 ansi_dark，即使切换浅色主题也不变。 | 随当前主题选择代码配色；本轮只确认固定配置，未测量所有终端的实际对比度。 |

通用 JSON 展示共影响 30 个顶层命令及其子命令，入口来自 `tui/commands/__init__.py:20–50`：

- 会话和执行：`/session /plan /think /attach /draft /stop /todo /subagents /timeline /context /recover /undo /redo /reset /compact`。
- 配置和能力：`/settings /providers /model /persona /plugin`。
- 资料：`/memory /kb /wiki`，包括文档正文、查询回答和导入进度。
- 观测和评估：`/stats /logs /trace /health /alerts /audit /eval`。

菜单中部分有副作用的操作只显示完成通知，但仍使用相同命令执行器；直接输入命令、查询操作和后台结果回放仍会遇到通用 JSON。旧 `/skill`、`/mcp` 路径已有专用格式化，不应一并认定为“完全没处理”。用户输入、复制全文和明确的原始诊断视图保持原文也不应算作缺陷。

`display_probe.py` 已在真实 TUI 内验证命令 JSON、思考原始 Markdown、写文件字典、shell 缺少 command 摘要、原始全文与历史工具结果。原始值在 `display.json`，对应 Textual 合成画面在 `commands.svg`、`tools.svg`、`full-output.svg`、`restored.svg`。其余表项是对明确渲染路径的静态确认，未逐一执行需要外部服务的命令。

## 次要刷新开销

这些问题确实存在，但不能用来替代上面的“内容攒到结束”主因。

- 回答每个 token 都 `call_from_thread()` 同步等待 UI，刷新 ActivityStatus、调用 fit_footer，排队整段 Text 更新和 follow_output。关闭状态刷新这一离线对照后，单次事件处理的中位耗时从约 0.448ms 降到 0.023ms；普通小回答的合成间隔仍约 16.7ms，不能据此宣称已复现持续掉帧。
- ReasoningBlock 固定 50ms 定时刷新。160 字的 3 次测量中，合成间隔中位数的中位值约 50.4ms，P95 中位值约 66.9ms。这是思考区的更新频率限制。
- 子代理 token 在 `execution.py:275–289` 跳过内容展示后，仍落到 `:308–310` 的 follow_output 与 `_refresh_workspace()`。后者在 UI 线程查 SQLite 的历史子任务摘要、读取恢复数据并更新组件。160 个子代理 token 使工作区刷新次数从 7 次增加到 167 次，每次测试都一致；历史摘要查询也随之重复。
- 160 个一字片段突发产生，在 3 次独立会话测量中，最后事件等待消费的延迟中位值约 201.7ms。它说明逐事件同步消费有额外成本，不等于真实模型会一次生成这么多独立片段。
- 长文本每次用累计全文构建 Text，并重新参与布局。16,000 字对照的合成间隔 P95 中位值约 66.2ms，最长间隔的中位值约 121.8ms。这个放大因素与用户明确的小文本整段输出是两回事。

`probe.py` 在 80×24 的真实 Textual run_test 中记录事件生产、进入 UI、Static.update 和 compositor 刷新的时间。8 种场景，每种 3 次，共 24 次；每次 160 个主流片段。child 场景每主片段额外发一个子代理片段；history 场景预置 2,000 条历史结构事件；no-refresh 与 without-status 仅在测量进程里替换相应回调，不修改生产源码。这些是解释成本的对照，不是已交付的修复。

## 环境、复现与验证

环境为 Windows 11 10.0.26100、Python 3.13.6、Textual 8.2.6、Rich 15.0.0、pytest 9.1.1。模型、配置和数据库都隔离在临时 AGENTNEXUS_HOME，未调用远程模型。Textual headless 合成测量不包含物理终端呈现时间，未声称覆盖 Windows Terminal、VS Code 等宿主的显示性能。

在仓库根目录运行：

```powershell
rtk proxy python -X utf8 log/2026-11-02-tui-audit/upstream_probe.py
rtk proxy python -X utf8 log/2026-11-02-tui-audit/display_probe.py
rtk proxy python -X utf8 log/2026-11-02-tui-audit/probe.py --repeats 3 --cases small reasoning burst without-status long-prefix child child-history child-history-no-refresh --output log/2026-11-02-tui-audit/isolated
rtk proxy python -X utf8 -m pytest tests/unit/test_protocol_output.py tests/unit/test_tui_message.py tests/unit/test_tui_chat_static.py -q --tb=short --junitxml=log/2026-11-02-tui-audit/validation.xml
rtk ruff check log/2026-11-02-tui-audit/probe.py log/2026-11-02-tui-audit/upstream_probe.py log/2026-11-02-tui-audit/display_probe.py
rtk proxy python -X utf8 scripts/check_no_comments.py
rtk git diff --check
```

- `upstream.json`：18 次真实 Agent 分片输出测量，含各可见片段的时间和是否在模型返回后发布。
- `upstream-tui.json`：普通文字、代码、JSON 的 3 次中途暂停端到端验证。
- `isolated/measurements.json`：最终 UI 开销测量，含 24 次独立会话原始时间点及环境。
- `display.json` 和 4 张 SVG：真实显示内容和合成画面。
- `validation.xml`：相关现有测试 55 项通过。尤其 `test_protocol_output.py:101–107,267–278` 只检查最终拼接内容；`:281–291` 仅检查普通文本在模型返回前可见，缺少行内代码、代码块、业务 JSON 和 JSON 策略的同类时序约束。

初步 `measurements.json` 和 `baseline/measurements.json` 保留调查过程，不用于最终量化结论。它们在脚本修订前复用同一会话，不能作为独立样本。首次探针错误读取了 Static 的私有属性，改为公开 content 属性后完成；首次历史展示验证因版本历史优先于内存而没有进入工具分支，明确切换到内存恢复路径后复现。均为探针修正，没有修改产品代码。

没有生产修复，因此没有修复提交、修复后数据或已验证的改善百分比。没有做远程模型采样，也没有读取用户实际会话来断言其当时采用哪一种调用策略。已复现的原生代码缓冲行为不依赖该信息。

## 修复建议与实施边界

优先修复协议识别和发布之间的边界，再处理显示一致性。推荐有限前缀判定加增量解析：普通 Markdown 确认为正文后继续透传，真正的控制对象保持内部处理；JSON 协议中只增量解码和发布 answer 的字符串值，正确处理跨片段转义、截断续写和重复发布。仅删除过滤会重现旧缺陷；在模型结束后给整段内容加打字动画无法恢复真实首段延迟。

这涉及跨模块展示契约和流式解析选择，按项目 AGENTS.md 属于需要确认的 Heavyweight 工作。本轮仅给出可审阅的 4+1 方案，未开始实施：

1. 目标：普通正文、行内代码、代码块和 JSON 模式的最终回答在模型结束前持续可见；控制协议不进入正文；命令和工具先呈现可读结果。
2. 非目标：更换模型服务、重做 TUI 导航、修改数据库结构或删除原始输出能力。
3. 影响模块：`agents/output_stream.py`、`agents/re_act_agent.py`、`services/chat.py` 的结果展示契约、`tui/execution.py`、`tui/widgets/message.py`、命令结果与历史恢复入口，以及相应协议/TUI 测试。共享事件字段若需调整，先核对桌面端消费者。
4. 回退：按下面提交单元分别回退生产改动和测试；不引入存储迁移，原始结果仍可检查和复制。增量发布的协议修复与纯展示改动保持可独立验证。
5. 提交拆分：先补“模型尚未返回时正文已可见”的失败时序用例并修协议输出；再以真实 structured result 驱动工具实时/历史展示并修 diff；之后按命令类别逐批替换 JSON 默认页；最后合并刷新、消除子代理 token 引发的全量查询并用现有探针复测。每一步都单独完成相关回归。

验收必须包含跨 token 的反引号、花括号、转义换行和引号，含协议形状的业务代码示例，损坏工具控制对象，工具事件与正文顺序，取消和截断续写，以及实时/恢复/全文的一致性。仅断言最后的答案相同不足以验收流式行为。

## 2026-11-02 修复实施

用户在调查结论之后明确授权开始改善与修复。本节记录实施结果，上文“没有生产修复”等说明保留为调查阶段的历史状态，不代表当前工作区。

### 实际改动

- `agents/output_stream.py` 改为前缀判定和增量 answer 解码。普通正文一旦确认为正文，后续反引号和花括号不再关闭流式。顶层 answer 按输入片段解码，支持分片转义、Unicode 与代理项对；thought、tool 和 params 保持内部处理，嵌套字符串不作为顶层 answer 输出。finish 只补尚未发布的部分。
- `services/chat.py` 在工具完成事件中增加可选 structured_result，保留现有 result、raw_result 和桌面事件映射。旧字段的类型和含义不变，桌面消费者不需要改动。
- 新增 `tui/presentation.py`。工具显示、旧历史字符串解析、通用命令和记录页使用相同的可读值与状态标签。文件变更保留 diff 颜色；shell 显示命令、输出通道、退出码和失败状态；预览限制为 40 行或 4,000 字符，全文保留。
- 30 个通用命令取消 JSON 默认阅读页。计划模式、思考强度、草稿、附件和待办具有专用状态或空状态；其他命令把结构化值转为带标签的内容与列表，Wiki 正文保留 Markdown。原始 JSON 保存在消息的原文中。
- 思考与回答通过 MarkdownBody 在 Textual 刷新帧之间合并更新，代码主题随深浅主题切换。没有在响应结束后添加模拟打字动画。
- RecordScreen 默认阅读视图，R 切换完整原文以供选择和复制；Inspector 默认 Markdown 阅读视图，V 切换原文。保留原文选择、键盘浏览及更新时的阅读位置。子代理消息、待办和送达状态使用统一标签。
- 子代理高频 token 不再引发工作区刷新或进入只供主对话重放的列表。主代理每片段不再重算状态栏，滚动请求按刷新帧合并；阶段改变、结构事件和一秒状态轮询继续更新实际任务状态。
- 错误与降级通知提供中文摘要和恢复建议，原始异常仍可查看。

### TDD 与修正证据

所有行为改动先由实际 Agent 事件或运行中的 Textual 应用产生失败断言，再实现。没有仅依据属性值认定画面已更新。

| 问题与假设 | 失败证据 | 改动与验证 |
| --- | --- | --- |
| 过滤器把代码与 answer 都留到结束 | `stream-red.xml` 的 6 个时序用例失败 | 前缀分类与增量解码；`stream-final.xml` 中协议、取消、中断、截断共 58 项通过 |
| JSON 围栏的首行尚未完整就被判作普通文本 | `stream-boundaries-red.xml` 以及修正有效工具参数后的 native 失败断言 | 等待 json 围栏前缀完成，协议不作为正文发布 |
| 结构化工具结果丢失展示语义 | `tools-red.xml` | 保留 structured_result，并使实时与历史共用工具展示函数 |
| Markdown 仅在完成后渲染 | `markdown-red.xml` | 实际合成画面在 run 结束前不再包含粗体和行内代码标记 |
| 挂载期间的新片段没有同步给已 compose 的子节点 | `markdown-green.xml` 的初次失败与 `markdown-final.xml` | 挂载完成后从所属消息的最新内容同步，不依赖 compose 时的内容快照 |
| 命令仍显示 false/null/[] | `commands-red.xml` 的 5 个用例失败 | `commands-green.xml` 的 7 项通过，后续统一纳入完整 TUI 回归 |
| 子代理 token 导致重复历史查询 | `refresh-red.xml` 实测 168 次摘要查询 | 跳过不展示的高频事件，`refresh-green.xml` 的 40 项通过 |
| 原始字符串缺失超时类型信息，恢复建议变成泛化失败 | `failure-red.xml` 及首次修正仍缺连接建议的用例 | 使用服务已分类的 reason 与原始 detail 共同生成说明，原文单独保留；`failure-green.xml` 通过 |
| shell 实际协议使用 exit_code，不能只检测演示用的“退出码”标记 | `shell-red.xml` 的成功与失败用例 | 同时读取实际 exit_code 与旧标记，`shell-green.xml` 通过 |
| 工具错误旗标被展示层忽略 | `tool-error-red.xml` | 传递完成事件的 error，独立于正文是否包含错误关键词 |
| 画面中标题已完成，正文仍是 executing... | `mount-red.xml` 的确定性挂载时机测试和工具画面检查 | 工具模型更新同步至已 compose 的子节点，挂载结束后再次同步当前结果。状态使用独立 `_tool_running`，避免覆盖 Textual 自身的 `_running`。`presentation-green.xml` 的 26 项通过 |

布局测试同步改为检查默认阅读视图，并分别验证阅读与原文滚动位置。无默认 Agent 包的运行测试改为检查“暂无待办任务”，原始模块错误在原文中验证；其模块隔离要求没有放宽。

### 流式前后对比

同一离线模型、同样的 5ms 字符片段和 3 次重复。修改后原始数据位于 `after/upstream.json`，中途暂停时的实际 TUI 检查位于 `after/upstream-tui.json`。

| 场景 | 修复前可见片段 | 修复后可见片段 | 模型返回前的结果 |
| --- | ---: | ---: | --- |
| 普通原生文字 | 19 | 19 | 全部持续显示 |
| 行内代码回答 | 5 | 27 | 全部 27 字在返回前发布 |
| 代码块回答 | 1 | 35 | 全部 38 字在返回前发布 |
| 业务 JSON | 1 | 27 | 全部 34 字在返回前发布 |
| JSON_MODE answer | 1 | 16 | answer 的 16 字逐步显示，外壳不展示 |
| PROMPT_JSON answer | 1 | 16 | answer 的 16 字逐步显示，外壳不展示 |

真实 TUI 在模型暂停时，代码场景已显示 `print(`，JSON 场景已显示“这是一段”；解除暂停后最终回答正确，无重复片段。这里的模拟片段数量证明发布时机，不能换算成远程服务吞吐量。

### UI 更新测量

最终按帧合并版本的数据位于 `after/final-ui/measurements.json`。6 个场景，每个 3 次，共 18 次。与调查阶段 `isolated/measurements.json` 使用相同窗口、相同片段数量与字符数。下表均先求各次运行的指标，再取 3 次的中位数，单位为毫秒。

| 指标 | 修复前 | 修复后 |
| --- | ---: | ---: |
| 普通短回答合成间隔 P50 | 16.665 | 16.669 |
| 思考区合成间隔 P50 | 50.357 | 16.719 |
| 主 token 事件处理 P50 | 0.448 | 0.023 |
| 160 个突发片段最后事件的排队延迟 | 201.666 | 45.415 |
| 子代理场景的工作区刷新次数 | 167 | 7 |
| 有 2,000 条历史事件时的工作区刷新次数 | 167 | 7 |

曾测试固定 1/30 秒定时合并，短回答实际间隔约 42ms，因此没有保留该方案。其原始结果在 `after/ui/measurements.json`，仅作中间试验，不能作为当前实现的数据。

限制：这些是本地 headless 诊断测量，部分重复与相关 pytest 检查时间相邻或重叠，不是专用隔离性能机的严格基准。确定性的片段发布、查询次数及最终文字正确性由独立断言保证。16,000 字工作负载的尾部排队延迟没有证明改善，长 Markdown 仍按帧重建 Rich 渲染结果，未加入文档虚拟化；不宣称消除了所有长文渲染开销。

### 当前验证与复现

保持原 Windows/Python/Textual/Rich 环境；验证时生产代码改动以基线提交加工作区 diff 表示。没有修改数据库结构或实际用户配置。没有调用远程模型验证上游服务行为。

```powershell
rtk proxy python -X utf8 log/2026-11-02-tui-audit/upstream_probe.py --expect-streaming --output log/2026-11-02-tui-audit/after/upstream.json
rtk proxy python -X utf8 log/2026-11-02-tui-audit/display_probe.py --expect-readable --output log/2026-11-02-tui-audit/after
rtk proxy python -X utf8 log/2026-11-02-tui-audit/probe.py --repeats 3 --cases small reasoning burst child child-history long-prefix --output log/2026-11-02-tui-audit/after/final-ui
rtk proxy python -X utf8 -m pytest tests/unit tests/integration tests/security --ignore=tests/unit/test_grep_search.py -q --tb=short --timeout=60 --junitxml=log/2026-11-02-tui-audit/backend-verified.xml
rtk ruff check agentnexus/agents/output_stream.py agentnexus/tui agentnexus/services/chat.py tests/unit/test_protocol_output.py tests/unit/test_tui_presentation.py tests/unit/test_tui_layout.py tests/unit/test_tui_removed_agent.py
rtk proxy python -X utf8 scripts/check_no_comments.py
rtk git diff --check
```

首次整体运行在已有 `test_grep_search.py::TestGrepSearch::test_rg_not_available` 超时，该测试从当前目录递归扫描整个仓库。没有修改此项无关产品逻辑或跳过其验证，改为在小目录执行该文件，`grep-isolated.xml` 记录 21 项通过。复现其隔离运行，在一个小目录中执行 `rtk proxy python -X utf8 -m pytest D:/code/AgentNexus/tests/unit/test_grep_search.py -q --tb=short --timeout=20 --junitxml=D:/code/AgentNexus/log/2026-11-02-tui-audit/grep-isolated.xml`。

中间的大范围回归报告保留为失败定位证据：`backend-without-grep.xml` 的 3 项失败对应旧 JSON/错误文字断言，`backend-green.xml` 的 1 项失败对应工具挂载竞态。名称中的 green 是当时计划的输出文件名，不代表该次结果已经全绿。最终验证应以 `backend-verified.xml` 及本节末追加的结果为准。

`after/commands.svg`、`after/tools.svg`、`after/full-output.svg`、`after/restored.svg` 是真实 Textual 合成画面，PNG 为这些本地 SVG 的浏览器栅格化副本；已经查看实际图像，而非只核对属性。终端原生颜色和 NO_COLOR 仍由宿主决定。

### 最终验证结果

最终生产源码及测试的 SHA-256 位于 `2026-11-02-tui-audit/revision.json`，共 15 个文件，基线仍为 `987833e2cc9e9a18eed47b85f844e7494f9d3f85`。该清单的 committed=false 表示验证当时尚未创建提交。

| 验证 | 最终结果 | 原始记录 |
| --- | --- | --- |
| 后端、集成、安全，排除另行隔离执行的 grep 文件 | 5,054 项通过，5 项跳过，353.10 秒 | `backend-verified.xml` |
| grep 文件在小目录隔离执行 | 21 项通过，0.30 秒 | `grep-isolated.xml` |
| 最终展示专项，含挂载竞态、shell 错误、Markdown、原文切换与查询次数 | 14 项通过，4.24 秒 | `presentation-final.xml` |
| 真实 Agent 离线片段测量 | 6 场景各 3 次，均正确且在完成前发布 | `after/upstream.json` |
| 暂停模型时检查真实 TUI | 普通文本、代码、JSON 均已有可见正文，最终内容正确 | `after/upstream-tui.json` |
| Ruff、无注释门禁、git diff --check | 全部通过 | 终端执行记录 |

两组互不重叠的主回归合计 5,075 项通过、5 项跳过。大范围回归保留 9 条既有 MCP/realtime 测试的未等待协程警告，不来自此次修改。显示专项是主回归的子集，不重复计入总数。

收尾时再次导出并查看工具画面，确认正文中的 diff、shell 通道和退出码正确，已完成的工具不再残留 executing...。最终大范围回归之后没有再修改生产代码。

用户随后授权提交。修复代码、测试和本记录一同提交，提交说明为 `fix(tui): restore streaming and format terminal output`。可用 `rtk git log --diff-filter=A --format='%h %s' -- log/2026-11-02-tui-output-streaming.md` 查询对应提交。

提交归档时清除生成的 SVG 和 JUnit 报告中的行尾空白，测试状态、测量数据和图形内容保持不变。
