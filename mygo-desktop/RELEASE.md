AgentNexus now ships a MyGo desktop host on Windows, macOS and Linux. The React interface and local Go service are retained. These installers do not bundle Electron.

- Windows x64 requires Windows 10 or 11 and [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/). Close the previous app before running Setup.
- macOS 13 or later uses WKWebView. Choose the arm64 DMG for Apple Silicon and the other DMG for Intel. The app is ad hoc signed and is not notarized.
- Linux x64 requires GTK 4.14+ and WebKitGTK 6.0, including for AppImage. On Ubuntu 24.04 install `libgtk-4-1 libwebkitgtk-6.0-4`. Prefer the deb on systems that restrict unprivileged user namespaces. It ships an AppArmor profile for WebKit's sandbox at the installed path. AppImage may be blocked on these systems. Run `chmod +x` on the AppImage after downloading.

Before upgrading, close all AgentNexus processes and back up `~/.agentnexus` (or `AGENTNEXUS_HOME`) and the previous desktop profile. This build uses the same backend data directory. On first launch it copies the project list and imports supported local preferences, drafts and recovery records from the previous desktop profile. It leaves the original desktop profile in place. Changes to desktop-only settings and drafts are not synchronized back to older versions. Save any new drafts before downgrading. See the [upgrade guide](https://github.com/paipaipai666/agent-nexus/blob/v0.2.20/mygo-desktop/README.md).

Verify the downloads with `SHA256SUMS.txt`. Windows packages do not carry an Authenticode publisher signature.
