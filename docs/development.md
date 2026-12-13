# Development

[English](#build) · [简体中文](#简体中文)

## Build

Use Go 1.26 with toolchain downloads enabled (see `go.mod`), Node.js 24 with npm, and Git. Run from the repository root. Go embeds the frontend output, so build the frontend before running Go tests on a fresh checkout.

```sh
npm ci --prefix frontend
npm --prefix frontend run build
go mod verify
go test -count=1 ./...
go vet ./...
```

### Windows x64

Install PowerShell 7 and WebView2. The project script builds the frontend, checks version consistency and runs the requested task. Packaging generates the Windows resource object before linking the GUI executable.

```powershell
.\scripts\project.ps1 dev
.\scripts\project.ps1 check
.\scripts\project.ps1 test
.\scripts\project.ps1 package
```

### macOS

Install Xcode Command Line Tools and Python 3.9+. The packaging script builds both architectures, creates a Universal 2 app bundle and performs local signing and verification.

```sh
go run .
python3 scripts/build_macos.py
```

For an experimental cross-build on another host use `python scripts/build_macos.py --rcodesign PATH` with a trusted copy of [rcodesign](https://github.com/indygreg/apple-platform-rs). This uses the Wails purego backend. The result is ad-hoc signed. Developer ID signing, notarization and interactive Mac testing are separate steps.

## Code map and tests

- `internal/watch` owns discovery, Git comparisons, update plans, backups, removal and history. Both the Wails desktop bindings and optional loopback dashboard reuse it.
- `frontend/src` contains the React UI, strict TypeScript and transport adapter. Run `npm --prefix frontend run icons` to rebuild icon resources from the Lucide Boxes glyph.
- CLI version and report parsing live in `internal/watch/skills.go`. Check the upstream agent registry against `agent_catalog.go` and `agents.go` on upgrades.
- Use isolated home, settings, cache and project directories for write tests. Verify cancellation, stale previews, same-name skills in separate scopes, recovery after a concurrent edit and refusal to overwrite a new installation.
- On Windows test the real tray overflow menu with the window visible and hidden. Click Exit and wait without further input. Also test Esc, reopening a second version, and notification clicks.
- On macOS verify Finder launch, discovery of Node and Git, private Git authentication, menu bar behavior and notification permission.

## Release checklist

Keep the version in `main.go`, `skilldock.manifest`, `frontend/package.json` and its lock file in sync. Update both READMEs and the changelog. Build in a clean checkout, inspect the ZIPs for private data and unexpected files, and publish SHA-256 checksums. Keep previews marked as pre-releases. Do not put signing keys in the repository.

## 简体中文

从仓库根目录运行命令。需要 Go 1.26 工具链、Node.js 24、npm 和 Git。首次克隆后按照上方构建命令先执行 `npm ci --prefix frontend`，再构建前端。Go 会嵌入前端产物，之后即可执行 `go test -count=1 ./...` 和 `go vet ./...`。

- Windows x64 使用 PowerShell 7 和 WebView2。运行 `.\scripts\project.ps1 dev` 启动，运行 `.\scripts\project.ps1 package` 生成 EXE 和 ZIP。
- macOS 安装 Xcode 命令行工具及 Python 3.9 以上版本。用 `go run .` 启动，运行 `python3 scripts/build_macos.py` 构建 Universal 2 临时签名包。其他主机可用 `--rcodesign` 指定工具交叉编译，仍需真机验证。
- `internal/watch` 是各入口共用的业务逻辑，`frontend/src` 是 React 和 TypeScript 前端。修改图标后执行 `npm --prefix frontend run icons`。升级 CLI 时需重新确认输出解析、目录规则与锁文件兼容性。
- 写入测试请隔离用户目录、缓存、设置和项目。重点验证取消、版本变化、同名多份安装、个人配置和失败恢复。Windows 应实测鼠标点击托盘菜单退出，Mac 应验证 Finder 启动、菜单栏、系统通知和私有仓库认证。
- 发布前核对版本号、两份 README、更新记录与许可证，检查 ZIP 内容并生成 SHA-256 清单。
