> **[中文](Getting-Started.md) | [English](Getting-Started.en.md)**

# Getting Started

## Install the desktop app

Open the Assets section of a version on the [releases page](https://github.com/paipaipai666/agent-nexus/releases) and choose the package for your system.

| System | Package |
| --- | --- |
| Windows x64 | Run the `.exe` installer. |
| macOS | Open the `.dmg` and drag the app into Applications. Choose Apple silicon (arm64) or Intel (x64) to match your Mac. |
| Linux x64 | Make the `.AppImage` executable and launch it, or install the `.deb` on a distribution that supports it. |

The desktop app starts its bundled backend when you open it. If a package is unavailable for your system, you can [build the desktop app from source](#build-the-desktop-app-from-source).

## Connect a model

Windows 10/11 requires WebView2 Runtime. macOS requires version 13 or later. Both Linux packages require GTK 4.14+ and WebKitGTK 6.0. Close the previous app and back up your data before upgrading. See the [upgrade notes](../mygo-desktop/RELEASE.md).

Open AgentNexus. If the chat window prompts you to configure a model, open the setup from that prompt. Have the provider's **service URL** and **model ID** ready, along with its **API key** if required. The service URL starts with `https://` or `http://`. If the connection fails, check the fields mentioned in the error and try again.

Sessions, memory, and trace logs are stored on your machine. The model service you configure processes requests, which may contain your task description and project content the agent reads for the task.

## Open a project and try your first task

Choose **打开项目文件夹** (Open project folder), select a project you know, and check the active workspace in the chat window. The **理解这个项目** (Understand this project) starter puts a read-only request in the composer for you to review or edit before sending.

> Explain what this project does, outline its main modules, and point me to the files I should read first. Inspect the project without changing any files.

Review the agent's activity and final answer in the session, then ask follow-up questions as needed. If the agent asks for approval, review the proposed action before deciding.

## Terminal interface (TUI)

Building the command-line program from source requires Go 1.26 or newer. Run the command for your system from the repository root.

```bash
go -C go build -o ../nexus ./cmd/nexus
```

On Windows, run this command in PowerShell.

```powershell
go -C go build -o ../nexus.exe ./cmd/nexus
```

Run `nexus init` on first use and enter the API key, model ID, and service URL when prompted. The configuration is saved to `~/.agentnexus/config.yaml`. Add the binary to `PATH` or invoke it by its full path. Switch to the folder you want to work in and run `nexus tui`.

Press `Enter` to send and `Ctrl+N` to start a new session. When the agent asks for approval, press `y` to approve or `n` or `Esc` to deny. Run `nexus --continue` to resume the most recent session in the current directory or `nexus --continue=<session_id>` to resume a specific session. See the [terminal guide](CLI-TUI-Detailed.en.md) for more shortcuts.

## Build the desktop app from source

Use Go 1.27.3 or newer and Node.js 22. From the repository root, open `desktop`, install dependencies, and build the app.

```bash
cd desktop
npm ci
npm run build
```

The installer goes into `mygo-desktop/build/packages/`. Start an isolated development profile with `npm run mygo:dev` from `desktop`. See the [development guide](Development.en.md).

## Run the API server separately

For development and integrations, run `nexus serve`. It listens on `127.0.0.1:18765` by default. Use `nexus serve --port 3000` to choose a port. Once ready, it prints the port and authentication token to standard output. See the [command reference](Commands.en.md).

## Next steps

- [Commands](Commands.en.md)
- [Configuration](Configuration.en.md)
- [Agent engine](ReAct-Agent.en.md)
