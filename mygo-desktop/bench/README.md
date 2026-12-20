# AgentNexus 桌面端 Windows 对照实验

用于对比 Electron 与 MyGo 的 Windows x64 生产构建。探针只注入 `mygo-desktop/build/comparison/` 下的测试副本。所有会话、SQLite 数据和模型响应均在本机创建。不要在同时运行其他测试或占用端口 18765 时执行。窗口会多次自动打开、滚动和关闭，测试期间保持屏幕解锁、窗口可见和电源状态一致。

## 准备

需要 Go 1.27.3+、Node、`desktop/node_modules`、Windows WebView2，以及 Python 的 `psutil` 和 `playwright`。测试环境使用 Python 3.13.6、psutil 7.2.2 和 Playwright 1.60.0。Playwright 直接连接两个应用的调试端口，无需另装浏览器。Electron 的 Windows x64 压缩包取自 `%LOCALAPPDATA%\electron\Cache`，解压前用当前 Electron npm 包的 SHA-256 清单校验。

在仓库根目录逐条执行。`prepare.py` 会重新构建验证版，先关闭正在使用该构建的窗口。原始样本使用独占创建，重复实验时换一个批次名称，避免覆盖已有的 JSONL。

```powershell
rtk python -X utf8 mygo-desktop/bench/prepare.py
rtk python -X utf8 mygo-desktop/bench/run.py comparison01 --pairs 6
rtk python -X utf8 mygo-desktop/bench/report.py comparison01
rtk python -X utf8 mygo-desktop/bench/control.py idle01 normal
rtk python -X utf8 mygo-desktop/bench/report.py idle01
rtk python -X utf8 mygo-desktop/bench/polling.py polling01
rtk python -X utf8 mygo-desktop/bench/control.py software01 software
rtk python -X utf8 mygo-desktop/bench/report.py software01
rtk python -X utf8 mygo-desktop/bench/control.py graphics01 graphics
rtk python -X utf8 mygo-desktop/bench/report.py graphics01
```

## 试验设计

- `run.py` 在奇数组中按 Electron 新配置、MyGo 新配置、MyGo 复用配置、Electron 复用配置的顺序运行，偶数组交换两者。每轮均重新启动进程，操作系统文件缓存保留。新配置只测启动和退出，同组第二次启动复用各自目录并增加交互负载。
- `probe.js` 在 React 加载前注册观察器。记录启动进程到消息输入框挂载及连续两个动画帧后的可见检查。页面加载完成后才从调试端口读取已记录的时间。调试端口在启动时启用，自动化连接在启动后 2.5 秒开始。这个指标不保证已经完成模型初始化或首次绘制到显示器。
- 交互阶段视口统一为 1260 × 780 CSS 像素、1.5 倍缩放。空闲 5.5 秒后，在空白会话中发送同一问题。模型桩每 40 毫秒返回一段，共 100 段，约 4 秒后结束。逐帧观察页面内递增标记的数量。一次页面更新可以合并多段。再在隔离数据库写入 200 条交替角色的中文及 Markdown 消息，触发四页历史请求，使用 `requestAnimationFrame` 在 4 秒内从顶部滚到底部并返回。帧回调频率不代表显示器实际呈现的帧数。
- `control.py` 使用独立副本，不启用调试端口或模拟视口。正常模式交替启动四个新配置实例，等输入框可见后先等待 5 秒，再采样 20 秒空闲和同一会话连续两轮回复。软件模式另起两个 MyGo 实例，设置 WebView2 `--disable-gpu` 参数，初始等待后采样 5 秒空闲，再发两轮。该模式只用于排查首次回复停顿，不能直接和 20 秒组比较空闲资源。`graphics` 模式将两种设置的采样窗口统一到 5 秒，按默认、关闭 GPU、关闭 GPU、默认的顺序测试 MyGo。
- `polling.py` 在 Electron 临时副本中交替使用原先的 500 毫秒和当前的 75 毫秒启动轮询间隔。每种配置启动四次，使用独立新目录，其余设置与主实验的新配置启动相同。新版按启动超时常量和 `setTimeout` 引用定位轮询值，兼容旧版 `/alive` 地址旁的 500 毫秒常量。无法唯一定位时停止。该间隔只用于后端启动与重启。

## 首轮流式渲染的前后对照

`desktop/vite.config.ts` 为 Electron 设置构建标记，`mygo-desktop/build.mjs` 指定 Vite 的 `mygo` 模式。两端共享按需动效、输入框脉冲和 Markdown 复用。`--stream-baseline` 使用 `vite.e2e.config.ts` 的默认模式构建未开启桌面优化的对照页面，保留 `build/web` 的 MyGo 版本供比较。该对照页面不代表当前 Electron 正式前端。两组都启用硬件加速。运行普通的 `run.py` 主实验前，重新执行一次不带参数的 `prepare.py`。准备步骤会刷新 `manifest.json`，使用不同批次前请保留原清单。

```powershell
rtk python -X utf8 mygo-desktop/bench/prepare.py --stream-baseline
rtk python -X utf8 mygo-desktop/bench/stream.py repeat01 baseline candidate candidate baseline candidate baseline baseline candidate --full --gate
rtk python -X utf8 mygo-desktop/bench/report.py stream/repeat01
```

`--full` 等待 5 秒后再采样 5 秒空闲，省略时分别为 1 秒和 3 秒，适合排查。每个进程使用独立配置，连续收两轮各 100 段回复。`--gate` 会在数据写完后检查候选版每次的首段等待、首轮最长相邻文字更新间隔和最长相邻帧回调间隔，任一超过 150 ms 时退出码为非零。不含 `candidate` 时检查所有变体。仍可用 `report.py` 汇总这些样本。输出在 `log/2026-12-18-desktop-benchmark/stream/`，每批保留 JSONL、逐次 CSV 和分组 JSON，百分比按各组中位数计算。

`baseline` 使用默认 `md` 边框，`pulse` 仅在临时副本将其替换为 `pulse-inner`，`candidate` 读取实际构建。其他开关用于隔离渲染因素，见 `stream.py` 的 `CSS` 与 `PATCH`。编译器或依赖版本变化会使打包后匹配失效，脚本会中止匹配次数异常的实验。复测前需确认两份 JS 的摘要不同。

2026-12-18 的 `06-formal` 在 Windows 11、WebView2 159、RTX 4060 Laptop 上，每种设置运行 4 次。仅更换边框后，首轮最长相邻文字间隔中位数从 364.90 降到 84.75 ms，首轮进程树单核 CPU 从 109.16% 降到 66.82%，私有驻留从 228.65 降到 217.08 MiB。四次文字间隔均低于 150 ms，其中两次首段等待仍超过 150 ms。该批的 `candidate` 另改了气泡圆角，未采用。最终构建对应 `pulse`，消息动画与气泡圆角保持原样。

## MyGo 空闲 CPU 对照

`idle.py` 可直接使用 `node mygo-desktop/build.mjs` 的输出，只需要本机 WebView2 与上文 Python 依赖。测试不打开调试端口。`candidate` 读取 `mygo-desktop/build/`，`baseline` 读取 `mygo-desktop/build/idle-reference/`。同时运行两个版本时会检查宿主、后端摘要相同且前端 JS 摘要不同。只想检查当前版本可直接执行第一组命令。

```powershell
rtk node mygo-desktop/build.mjs
rtk python -X utf8 mygo-desktop/bench/idle.py current01 candidate --seconds 8 --turns --gate
```

在开始下一轮前端调优前，从上一版构建中保留 `web/`、`mygo-desktop.exe` 和 `agentnexus.exe`。以下快照命令会在已有参考目录时退出，避免覆盖。已有基线时可直接运行比较命令。

```powershell
rtk python -c "from pathlib import Path; import shutil; b=Path('mygo-desktop/build'); r=b/'idle-reference'; r.mkdir(); shutil.copytree(b/'web', r/'web'); shutil.copy2(b/'agentnexus.exe',r); shutil.copy2(b/'mygo-desktop.exe',r)"
```

完成改动并重新构建后，使用不同批次名运行。

```powershell
rtk python -X utf8 mygo-desktop/bench/idle.py compare01 baseline candidate candidate baseline candidate baseline baseline candidate --seconds 8 --turns --gate
rtk python -X utf8 mygo-desktop/bench/idle.py long01 candidate baseline --seconds 20 --gate
```

每次启动使用新配置。输入框可见后等待 3 秒再测首页。`--turns` 会再发两轮各 100 段的固定回复，第二轮结束后等待 600 ms 和 3 秒，再测会话页。`--seconds` 为每段空闲采样时长，范围 3 至 20 秒。每个样本的 CPU 为进程树在该窗口内的 CPU 时间增量之和除以采样首尾实际间隔，100% 为单个逻辑核心。`--gate` 检查每次候选构建的两段空闲 CPU，任一超过 10% 时返回非零退出码。未指定候选时检查所有版本。原始结果写入 `log/2026-12-20-desktop-idle/<批次>.jsonl`。

可在旧版参考构建上使用 `sidebar`、`heading`、`status` 和 `+` 组合，分别停用新建聊天边框、标题扫光、连接状态点。仅修改测试副本，依赖旧版的打包代码和选择器。每项都需结合实际动画列表判断。CSS 动画列表不包含 `border-beam` 通过 `requestAnimationFrame` 发起的 JS 更新。

2026-12-20 的 `05-formal` 使用上一轮流式优化构建作为旧版，Windows 11、165 Hz、WebView2 159.0.4402.55、RTX 4060 Laptop，AB、BA、BA、AB 交替。每次等待 3 秒，测 8 秒新会话首页，接收两轮后再测 8 秒。停止循环播放装饰性动效后，单核 CPU 中位数在首页从 45.51% 降为 2.09%，在回复结束后从 35.75% 降为 2.13%。首页进程树 USS 从 157.58 降为 132.79 MiB。4 次新版的首轮最长文字间隔分别为 58.6、68.7、54.9、175.5 ms。第 4 次超过 150 ms，不应将空闲 CPU 达标解读为首轮流式延迟完全解决。原始数据所在的 `log/` 由 Git 忽略，另存 `log/2026-12-20-desktop-idle.zip`。有证据包时可用包内的 `reference.py` 重建当时的基线。此前的 `--stream-baseline` 比较默认模式和当前 MyGo 模式，会包含这次新增的动效差异。

## WebView2 首轮长帧

`frames.py` 读取 `mygo-desktop/build/frame-reference/` 的 `baseline` 和 `mygo-desktop/build/` 的 `candidate`。先单独保存旧版的 `mygo-desktop.exe`、`agentnexus.exe` 和 `web/`，再构建新版。2026-12-20 证据包中的 `reference.py` 可在构建版本匹配时重建或校验旧版。执行时保持窗口可见，使用不同批次名。请在干净的终端运行，清除手工设置的 `AGENTNEXUS_MYGO_SYSTEM_RENDERER`，只在专门的回退对照中设为 `1`。

```powershell
rtk python -X utf8 mygo-desktop/bench/frames.py trace01 baseline candidate candidate baseline --trace
rtk python -X utf8 mygo-desktop/bench/frames.py frames01 baseline candidate candidate baseline candidate baseline baseline candidate --full --gate
rtk python -X utf8 mygo-desktop/bench/frame_history.py framesHistory01 candidate baseline baseline candidate
```

原始结果位于 `log/2026-12-20-desktop-frames/`。快测等待 3 秒后测 3 秒首页和一轮回复。`--full` 测 8 秒首页、两轮回复及 8 秒回复后空闲。`--gate` 对每次候选的每一轮分别检查首段、相邻文字更新、帧回调间隔均 ≤150 ms，关闭追踪时另检查各空闲窗口单核 CPU ≤10%。`frame_history.py` 先以新配置启动，再用同一配置重启，聚焦输入并加载 200 条记录，往返滚动 4 秒。此组启用调试端口及固定视口，单独报告。

`--trace` 使用 `websocket-client` 连接测试窗口的本机调试端口，记录 GPU 特性及 Chromium 事件，保留发送前 250 ms 至追踪结束的事件，最晚到发送后 1 秒。轨迹删除事件参数，仅保留线程和进程名称。`nexus-ws` 为页面收到的消息事件，`nexus-dom-N` 为 DOM 观察器读到的分段数，`nexus-frame-N` 为帧回调读取的分段数。调试开销可能改变时间分布，轨迹用于定位问题。`ganesh` 在基线上仅传入 `--disable-features=SkiaGraphite`，`previous` 使用上一轮空闲优化前的 `idle-reference`。`beam`、`corners`、`entrance`、`flat` 和 `spinners` 只修改临时副本。

## MyGo 长会话内存

`memory.py` 以 `mygo-desktop/build/memory-reference/` 为 `baseline`，`mygo-desktop/build/` 为 `candidate`。保留旧版两个可执行文件及整个 `web/` 目录后再构建新版。2026-12-20 内存证据包中的 `reference.py` 可用匹配的候选构建和包内前端资源重建旧版。保持窗口可见，不同时运行其他性能负载。

```powershell
rtk python -X utf8 mygo-desktop/bench/memory.py profile02 baseline short direct candidate --profile
rtk python -X utf8 mygo-desktop/bench/memory.py isolate02 beam stream-text history-text plain entrance baseline --profile
rtk python -X utf8 mygo-desktop/bench/memory.py memory02 baseline candidate candidate baseline candidate baseline baseline candidate --gate
```

输出在 `log/2026-12-20-desktop-memory/`，批次名称必须唯一。正式组每次先用新配置启动并退出，再用同一配置重启，聚焦输入框，接收一轮 100 段流式文字，分页加载 200 条历史并完成 4 秒往返滚动。`--gate` 逐次检查候选的滚动进程树平均 USS ≤230 MiB，没有候选时检查全部。历史加载、流式更新与 CPU 单独核验。

`--profile` 跳过预启动，在新配置中直接执行交互。快照按阶段记录 WebView2 角色、每个角色的 USS 字节数、JS 堆与内嵌引擎堆、DOM 计数。`gc` 快照仅在这组滚动结束后主动回收并等待 500 ms 采集。`direct` 省略流式，`short` 只加载 50 条历史。`beam`、`css` 和 `entrance` 分别试验取消输入框动效、替换为 CSS 脉冲和取消消息入场。`stream-text`、`history-text`、`plain` 分别试验流式、历史和全部助手消息的纯文本输出。`css-text` 同时使用 CSS 脉冲和纯文本流式。实验变体依赖当时的打包产物，只操作临时副本，纯文本变体会改变排版。对照结束后再用 `frames.py` 的双轮负载检查空闲和回复延迟，注意选择本轮基线及独立结果目录。

## 输出

结果在 `log/2026-12-18-desktop-benchmark/`。`manifest.json` 记录最近一次准备的构建与脚本摘要，`<批次>.jsonl` 每行一个完整进程生命周期。`report.py` 输出主实验逐次 CSV 和配对汇总 JSON。对照批次包含同一进程的 `turn1`、`turn2` 及浏览器上报的长任务。`resources` 每行包含阶段、单调时钟秒数和按 PID 组织的采样，依次为进程名、累计 CPU 秒数、工作集字节数、私有提交字节数及私有驻留字节数。CPU 按单个逻辑核心为 100% 计算。退出观察只跟踪本次启动的进程树，10 秒观察期后清理仍在运行的测试进程。
