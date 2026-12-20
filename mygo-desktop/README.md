# AgentNexus MyGo 验证版

这个独立 Go 模块使用 MyGo `v1.0.0-beta.14` 启动系统 WebView。它复用 `desktop/src` 和 `go/cmd/agentnexus`，保留后端进程及 HTTP、WebSocket 协议。现有 Electron 入口、CI 和发布流程保持原样。

## 在 Windows 上运行

使用 Go 1.27.3 或更高版本、Node.js、npm 和 WebView2 Runtime。在仓库根目录执行下列命令。已有 `desktop/node_modules` 时可跳过安装依赖。

```powershell
rtk npm --prefix desktop ci
rtk node mygo-desktop/build.mjs
rtk .\mygo-desktop\build\mygo-desktop.exe
```

也可以直接双击 `mygo-desktop/build/mygo-desktop.exe`。请将同目录的 `agentnexus.exe` 和 `web/` 一起保留。构建只更新 `mygo-desktop/build/`，不覆盖 Electron 产物。此版本使用 MyGo 的 Go API 和已有 Vite 工具，构建无需安装 Bun 或 MyGo CLI。

默认配置、项目记录、会话和数据库位于 `%APPDATA%\AgentNexus MyGo Preview`。可将 `AGENTNEXUS_MYGO_PROFILE` 设置为独立目录的绝对路径。请勿指向现有 Electron 数据目录或常用的 `.agentnexus`。首次使用请在设置中配置模型，或使用后端已有的模型环境变量。验证版仍会对选中的真实项目目录执行操作，测试时请使用临时项目。

## Windows 图形路径

预览版默认向 WebView2 传入 `--disable-features=SkiaGraphite`，缓解部分机器上首次回复时出现的光栅化长帧。GPU 合成和光栅化仍由运行时按设备能力启用。该 Chromium 参数可能随 WebView2 更新而变化，本机测试观察到空闲私有驻留内存增加。已经通过 `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS` 指定 `--enable-features` 或 `--disable-features` 时，程序保留原参数，不追加此项。

要对照系统默认路径，先退出预览版，在 PowerShell 中运行以下命令。回退只对本次启动生效。

```powershell
$env:AGENTNEXUS_MYGO_SYSTEM_RENDERER = '1'
try {
  Start-Process -FilePath .\mygo-desktop\build\mygo-desktop.exe -Wait
} finally {
  Remove-Item Env:AGENTNEXUS_MYGO_SYSTEM_RENDERER
}
```

## 连接与退出

前端通过 `bridge.js` 适配已有的 `window.electronAPI` 接口。HTTP 请求发往页面同源路径，桌面进程将 `/alive`、`/health` 和 `/api/` 转发给本次启动的本地服务。桌面进程保留关闭服务的权限。WebSocket 使用后端生成的随机令牌，每次重启重新获取。WebView 的原生文件拖入事件只在聊天输入区域生效。

正常退出先请求关闭服务，超时后终止进程。Windows 通过 Job Object 处理桌面进程被强制终止的情况。回到 Electron 时直接使用原入口，无需转换数据。

## 验证

先构建，再从仓库根目录运行以下检查。Windows 的 Go 竞态检测需要可用的 C 编译器。

```powershell
rtk go -C mygo-desktop vet ./...
rtk go -C mygo-desktop test -race -count=1 ./...
rtk npm --prefix desktop test
rtk node mygo-desktop/smoke.mjs
rtk node mygo-desktop/smoke.mjs --crash
```

Go 测试覆盖项目持久化、附件失效及后端生命周期。缺少同目录后端构建产物时会跳过生命周期测试。Windows 联调使用独立的临时目录和本地模型桩，通过 Playwright 连接实际 WebView2 窗口。测试自动提供文件夹与附件路径，验证真实文件检查、发消息、后端断开、从界面重启、原会话再次收发消息和退出。`--crash` 只强制终止测试自己启动的预览进程。

原生选择器交互、从资源管理器拖入文件、真实模型调用、非 Windows 系统运行、安装包和升级路径尚未验收。当前验证版不迁移 Electron 的 localStorage 或用户配置。
