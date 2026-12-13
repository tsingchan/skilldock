<p align="center">
  <img src="frontend/public/assets/skilldock.png" width="84" alt="SkillDock icon">
</p>
<h1 align="center">SkillDock</h1>
<p align="center"><strong>All your skills. One place.</strong></p>
<p align="center">
  A desktop manager for AI agent skills installed with <a href="https://github.com/vercel-labs/skills"><code>npx skills</code></a> on Windows and macOS.
</p>
<p align="center">
  <a href="README.zh-CN.md">简体中文</a> ·
  <a href="#download">Download</a> ·
  <a href="#first-check">Quick start</a> ·
  <a href="docs/privacy.md">Privacy</a> ·
  <a href="CONTRIBUTING.md">Contribute</a> ·
  <a href="LICENSE">MIT</a>
</p>

You installed the same skill in two projects. The upstream repository changed, and one copy has a private config file. SkillDock shows which installation has an update, what would change, and which files it will protect. You decide whether to update that copy.

![SkillDock showing shared, agent-specific and project skills, with the release-notes installation selected](docs/images/overview.png)

*The current interface is in Simplified Chinese. These screenshots use sample data.*

## Download

**[v0.11.0 preview](https://github.com/tsingchan/skilldock/releases/tag/v0.11.0)**

| Platform | Package | How to start |
| --- | --- | --- |
| Windows x64 | [Portable ZIP](https://github.com/tsingchan/skilldock/releases/download/v0.11.0/SkillDock-0.11.0-windows-amd64.zip) | Extract it and run `SkillDock.exe`. No installer required. |
| macOS 12+ · Apple silicon and Intel | [Universal ZIP](https://github.com/tsingchan/skilldock/releases/download/v0.11.0/SkillDock-0.11.0-macos-universal.zip) | Extract it and drag `SkillDock.app` to Applications. |

The Windows preview is unsigned and uses [WebView2](https://developer.microsoft.com/microsoft-edge/webview2/), which usually ships with Windows 11. The macOS preview uses system WebKit. It is ad-hoc signed, has not been notarized by Apple and still needs interactive testing on a Mac. Your OS may block the first launch. Follow your organization's software policy.

Compare the downloaded ZIP to [SHA256SUMS.txt](https://github.com/tsingchan/skilldock/releases/download/v0.11.0/SHA256SUMS.txt) before opening it.

```powershell
# Windows PowerShell
Get-FileHash .\SkillDock-0.11.0-windows-amd64.zip -Algorithm SHA256
```

```sh
# macOS Terminal
shasum -a 256 SkillDock-0.11.0-macos-universal.zip
```

**Upgrading from Skill Watch?** Quit the old app first. SkillDock reuses existing data folders when no new folder exists at the same location. See [storage locations](docs/privacy.md#local-data).

## First check

You can browse local skills and their descriptions without installing developer tools. For remote checks, diffs and updates, install [Git](https://git-scm.com/downloads) and [Node.js](https://nodejs.org/) 22.20.0 or later with npm. A current LTS version is recommended. Private repositories require working Git credentials on this computer.

1. Open **应用设置 → 运行环境** (Settings → Runtime) to check the tools. On first use, npm downloads the pinned `skills@1.10.1` CLI into the app cache. Restart the app after installing missing tools.
2. SkillDock reads shared installations from `~/.agents/skills` and the user lock file. **按 Agent 查看 → 管理** (Manage agents) starts with Claude Code, Cursor and Codex. Choose from 79 directory rules. These describe where tools look for skills. The agent itself controls which skills it loads.
3. Click **+** under **项目扫描目录** (Project folders) and choose a trusted repository or a parent folder. SkillDock looks for `skills-lock.json` and skill directories beneath it. Removing a folder from this list only changes the scan scope.
4. Open **有更新** (Updates), select an installation, then choose **查看差异** (Review changes). Check the scope, path and revision before confirming. Use the folder icon to open the installation in Explorer or Finder.

Install new skills with the [official Skills CLI](https://github.com/vercel-labs/skills). Run **检查更新** (Check for updates) to discover them in a selected scope. SkillDock can also repair a missing installation that has a valid lock entry.

## Review before writing

![A file-level update preview with the source revision, committer and changed lines](docs/images/diff.png)

- **Scoped updates.** Independent copies stay separate. Agents linked to the same physical directory see the same changes. A verified update requires an actual file difference. An unrelated commit elsewhere in a repository can leave the skill unchanged.
- **Local configuration.** When you copy a template such as `config.example.yaml` to `config.yaml`, review the protected files before updating. SkillDock stages the official CLI update in a temporary directory, checks the downloaded revision and contents, skips protected files, then verifies their exact bytes and restores missing files from backup.
- **Conflicts.** If the original version cannot be verified, or edited package code would be overwritten, look under **需关注** (Needs attention). A successful update has no one-click downgrade. Keep your own backup of important data. Direct CLI updates do not use SkillDock's safeguards.
- **Missing installations.** A lock entry without `SKILL.md` may be intentional in a sparse checkout. Preview the target, files and lock change before reinstalling. Repair can install a newer upstream revision. Undo is available while the restored files and lock entry remain unchanged.
- **Removal.** Confirm the exact installation or lock entry. Backups default to 30 days. Choose indefinite retention or explicitly confirm permanent removal. Restore from **已移除** (Removed) while the original location is free. [Recovery details](docs/privacy.md#recovery)

## Checks and history

The app checks on startup and by default waits one hour after a check finishes. Select 30 minutes, 1, 2, 4 or 8 hours, or startup and manual checks only. Scheduled checks share remote probes for the same repository and ref. SkillDock never installs an update on a timer.

Enable **桌面提醒** (Desktop notifications) and, if desired, **关闭后驻留** (Keep running after close). Click an update card to review one skill or open the pending list. Notification delivery depends on system permissions. Closing the window exits by default. **退出应用** (Quit) also exits from the tray or app.

![Activity history with dated checks and a panel showing per-skill results](docs/images/activity.png)

**活动记录** (Activity) shows check results, file counts, short commit IDs where available, actions and failures. Filter by date, skill, project or operation. A skill discovered after a terminal install is recorded as newly observed. The local timeline cannot identify who ran an external command.

## Privacy and project trust

Only add folders you trust. Checks contact repositories in installation records. Git handles authentication. SkillDock stores settings, backups and a bounded activity history on this computer. The optional browser mode binds to loopback. See the [data and network guide](docs/privacy.md) for telemetry, custom GitLab hosts and backup encryption.

## Build and contribute

SkillDock uses Go, Wails v3, React and TypeScript. To build from a checkout, install Go 1.26 with toolchain download enabled, Node.js 24 and Git, then run `npm ci --prefix frontend`.

| Platform | Build command |
| --- | --- |
| Windows · PowerShell 7 | `.\scripts\project.ps1 package` |
| macOS · Xcode Command Line Tools and Python 3.9+ | `python3 scripts/build_macos.py` |

Packages are written to `dist/`. See [development and testing](docs/development.md), [contributing](CONTRIBUTING.md) and [release notes](CHANGELOG.md).

[Report a bug](https://github.com/tsingchan/skilldock/issues/new/choose) · [Report a vulnerability privately](SECURITY.md) · [Community guidelines](CODE_OF_CONDUCT.md)

## License

[MIT](LICENSE) © 2026 tsingchan and SkillDock contributors. See [third-party notices](THIRD_PARTY_NOTICES.md). SkillDock is an independent project.
