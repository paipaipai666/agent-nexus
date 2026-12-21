# AgentNexus Desktop

桌面发行版使用 MyGo `v1.0.0-beta.14` 和系统 WebView。Windows 安装器、两种 macOS DMG、Linux AppImage 和 deb 使用同一套 React 源码与本地 Go 服务。旧 Electron 入口保留用于升级对照，不进入运行包。

## 安装与升级

- Windows 10/11 x64 需要 [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/)。先关闭旧版，再运行 Setup。Windows 安装包没有发布者数字签名。
- macOS 13+ 使用系统 WKWebView。Apple Silicon 选 arm64 DMG，Intel 选无架构后缀的 DMG。应用仅使用 ad hoc 签名，未经 Apple 公证，系统安全策略可能阻止运行。
- Linux x64 需要 GTK 4.14+ 和 WebKitGTK 6.0。Ubuntu 24.04 可安装 `libgtk-4-1 libwebkitgtk-6.0-4`。限制非特权用户命名空间的系统优先使用 deb，内附限定到安装路径的 AppArmor 规则，便于 WebKit 启动沙箱。这类系统可能阻止 AppImage 启动。AppImage 同样依赖这些系统库，下载后需要 `chmod +x`。构建 AppImage 还需要 `squashfs-tools`、`curl` 和网络连接。

升级前退出所有 AgentNexus 桌面和服务进程。备份整个 `~/.agentnexus`（自定义时为 `AGENTNEXUS_HOME`）和旧桌面配置目录，包括外部配置中另行指定的数据库与附件。Windows 的桌面配置根目录为 `%APPDATA%`，macOS 为 `~/Library/Application Support`，Linux 为 `$XDG_CONFIG_HOME` 或 `~/.config`。旧目录名为 `AgentNexus` 或 `agentnexus-desktop`。

正式版沿用后端数据目录，配置、会话、记忆和追踪记录继续由同一个 Go 后端管理。请勿同时运行旧版和新版。桌面项目保存在配置根目录的 `AgentNexus MyGo/workspace.json`。新目录不存在项目文件时会导入旧项目列表，兼容单项目 `workspace` 字段。首次进入 WebView 前，从旧版 Chromium 本地存储的临时副本读取主题、强调色、面板偏好、草稿、待提交信息与恢复记录。已存在的新值优先。附件只保存引用，移动过的文件需要重新选择。导入失败时可关闭旧版后重试。旧版的 WebView 预览隔离目录不自动合并。

回退前先另存新草稿，关闭应用并备份当前数据目录。重新安装先前的正式版会使用保留的旧桌面配置。若旧后端无法打开更新后的数据，先保留新数据，再从升级前备份恢复到独立目录，设置 `AGENTNEXUS_HOME` 指向该目录后启动旧版。旧备份没有升级之后的新增内容。桌面端新增草稿、主题和项目选择不会自动写回旧版。

## 构建与验证

使用 Go 1.27.3+ 和 Node.js 22。在仓库根目录执行下列命令。`mygo:dev` 使用 `mygo-desktop/build/development-profile`，打包检查另建临时配置。

```sh
rtk npm --prefix desktop ci
rtk npm --prefix desktop run mygo:dev
rtk npm --prefix desktop run build
rtk go -C mygo-desktop vet ./...
rtk go -C mygo-desktop test -race -count=1 ./...
rtk npm --prefix desktop test
```

三端桌面图标统一取自 `desktop/public/agentnexus-mark.png`。Windows 请使用上述构建命令，`build.mjs` 在链接前生成临时 `.syso`，将 16 至 256 像素的十种尺寸写入 MyGo 读取的图标组 1，同时嵌入 `desktop/package.json` 的版本号。单独执行 `go build` 会跳过资源生成。`check.mjs` 对打包前和安装后的主程序检查图标及版本。

安装包位于 `mygo-desktop/build/packages/`。`AGENTNEXUS_MYGO_PROFILE` 指定绝对路径时，工作区与后端均使用隔离目录，不导入 Electron 数据。不要将它指向正式目录。Windows 的真实聊天验证使用本地模型桩、临时目录和 WebView2，需串行执行。

```powershell
rtk node mygo-desktop/smoke.mjs
rtk node mygo-desktop/smoke.mjs --crash
```

## 宿主行为

宿主只允许一个实例。Go 后端在回环地址绑定动态端口，桌面页面通过同源路径访问 HTTP。除 `/alive` 外，宿主会为 HTTP 请求附加 Bearer 令牌，WebSocket 使用 `api_key`，令牌在每次启动后端时重新生成。窗口退出时宿主请求服务关闭，后端也监听父进程的输入管道。Windows 额外使用 Job Object。Windows 默认保留 GPU 加速并关闭 Skia Graphite，设置 `AGENTNEXUS_MYGO_SYSTEM_RENDERER=1` 可恢复系统默认路径。已有 WebView2 特性参数时保留调用方配置。
