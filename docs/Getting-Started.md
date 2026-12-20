> **[中文](Getting-Started.md) | [English](Getting-Started.en.md)**

# 快速开始

## 安装桌面应用

在[发布页](https://github.com/paipaipai666/agent-nexus/releases)展开所选版本的 Assets，按系统选择桌面安装包。

| 系统 | 安装包 |
| --- | --- |
| Windows x64 | 运行 `.exe` 安装程序。 |
| macOS | 打开 `.dmg`，把应用拖进「应用程序」。按设备选择 Apple 芯片版（arm64）或 Intel 版（x64）。 |
| Linux x64 | 赋予 `.AppImage` 执行权限后启动，或在支持 `.deb` 的发行版上安装 `.deb`。 |

桌面应用打开时会自动启动内置后端。如果所选版本没有适合你的安装包，可以[从源码构建桌面端](#从源码构建桌面端)。

## 连接模型

Windows 10/11 需要 WebView2 Runtime，macOS 需要 13 或更高版本。Linux 两种包都需要 GTK 4.14+ 和 WebKitGTK 6.0。升级前请关闭旧版并备份数据，参见[升级说明](../mygo-desktop/README.md)。

打开 AgentNexus。如果聊天界面提示尚未配置模型，进入模型连接流程。准备模型服务的 **服务地址**、**模型 ID** 和服务要求的 **API 密钥**。服务地址以 `https://` 或 `http://` 开头。连接失败时按提示核对对应字段，再试一次。

会话、记忆和执行日志保存在本机。模型请求会发送到你配置的服务，可能包含任务描述以及为完成任务读取的项目内容。

## 打开项目并开始第一个任务

点击 **打开项目文件夹**，选一个你熟悉的项目，并在聊天里确认当前工作区。选择 **理解这个项目** 会把只读任务填入输入框，你可以先改写，再发送。

> 请介绍这个项目的用途、主要模块，以及我可以从哪些文件开始阅读。请只查看项目，不要修改文件。

你可以在会话中查看代理的执行过程和最终回复，再按需追问。代理请求你确认某项操作时，先查看操作内容，再决定是否批准。

## 终端界面（TUI）

从源码构建命令行程序需要 Go 1.26 或更高版本。在仓库根目录执行对应系统的命令。

```bash
go -C go build -o ../nexus ./cmd/nexus
```

在 Windows PowerShell 中使用以下命令。

```powershell
go -C go build -o ../nexus.exe ./cmd/nexus
```

首次使用时运行 `nexus init`，按提示填写 API 密钥、模型 ID、服务地址。设置保存在 `~/.agentnexus/config.yaml`。把构建的程序加入 `PATH`，或通过完整路径调用。切换到要操作的项目目录，再执行 `nexus tui`。

按 `Enter` 发送消息，按 `Ctrl+N` 新建会话。等待操作确认时，按 `y` 批准，按 `n` 或 `Esc` 拒绝。运行 `nexus --continue` 可恢复当前目录的最近会话，`nexus --continue=<session_id>` 可恢复指定会话。更多快捷键见[终端界面详解](CLI-TUI-Detailed.md)。

## 从源码构建桌面端

准备 Go 1.27.3 或更高版本和 Node.js 22。从仓库根目录进入 `desktop`，安装依赖并构建。

```bash
cd desktop
npm ci
npm run build
```

安装包生成在 `mygo-desktop/build/packages/`。在 `desktop` 运行 `npm run mygo:dev` 可启动隔离开发配置。参见[开发指南](Development.md)。

## 单独运行 API 服务

开发与集成时可运行 `nexus serve`，默认监听 `127.0.0.1:18765`。可用 `nexus serve --port 3000` 指定端口。服务就绪后会在标准输出提供端口与鉴权 token。参见[命令参考](Commands.md)。

## 下一步

- [命令参考](Commands.md)
- [配置详解](Configuration.md)
- [代理执行引擎](ReAct-Agent.md)
