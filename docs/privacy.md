# Privacy and recovery

[English](#local-data) · [简体中文](#简体中文)

## Local data

SkillDock reads `SKILL.md`, lock files and installation directories to build the inventory. It reads file contents for comparison and backups. A skill can contain credentials or scripts, so review its source before installing it. Only add workspaces you trust.

| Purpose | Windows | macOS |
| --- | --- | --- |
| Settings and repair records | `%APPDATA%\SkillDock` | `~/Library/Application Support/SkillDock` |
| Activity history and removed items | `%LOCALAPPDATA%\SkillDock` | `~/Library/Application Support/SkillDock` |
| Cached CLI and temporary update backups | `%LOCALAPPDATA%\SkillDock` | `~/Library/Caches/SkillDock` |

The app checks each base directory separately. If a new data folder is absent, it can reuse a regular `Skill Watch` directory there. It does not move your files on startup. Close the previous app before switching.

- `settings.json` contains scan paths, excluded projects, selected agents and desktop preferences.
- `history/` stores names, short folder names, outcomes, counts, times and short commit IDs in plaintext. The current and previous segments each have a 4 MiB limit. The UI shows up to 1,000 recent entries. The history is editable by the local user and intended for personal review.
- `repairs/` stores the original lock entry and file checksums for undo. Lock entries can include private URLs.
- `removed/` contains recoverable archives. On Windows new archive payloads use the current user's DPAPI protection. Names, paths and dates remain readable. Older archives, temporary backups and macOS archives have no additional application encryption.
- Git checkouts and staging directories are created under the OS temporary directory. Cleanup is attempted after use. An interruption or failed rollback may leave recovery files. Protect them as you would the original files.

## Network and tools

The first remote check can use npm to cache `skills@1.10.1`. Checks contact configured Git remotes and use `DO_NOT_TRACK=1` for the CLI. User-initiated updates follow the CLI's audit and telemetry settings. Git can use your credential helper and URL rewrite rules. Diffs, command output and notifications may disclose project details on screen.

Browser links use HTTPS for GitHub.com and GitLab.com. To allow a self-hosted GitLab site, set `SKILLDOCK_TRUSTED_HOSTS` to a comma-separated list of exact hostnames in the app's environment, for example `gitlab.example.org`. Restart the app. This setting controls links only. It does not limit the remotes that Git checks.

The normal desktop app does not start the optional HTTP dashboard. The explicit `-web` mode uses loopback, a session token and origin checks. Do not proxy the local port to another machine.

## Recovery

1. A regular update verifies a staged package against the preview. The app backs up identified personal files before writing. It leaves those files in place, restores missing copies, then verifies the bytes. Concurrent edits stop the update. Keep the recovery location shown if rollback is incomplete.
2. Repair is available for verified missing installations with a new or empty target. Check for sparse checkout first. Undo requires the installed files and the relevant lock entry to remain unchanged.
3. Removing a scan root only changes preferences. Removing a skill can also change its lock entry. A standalone directory link is detached without deleting the target. Other links to a removed installation can stop working. Oversized directories (over 32 MiB), nested links and embedded Git repositories stop automatic removal.
4. Removed items default to 30 days. Expiry is checked at startup and hourly while the app runs. You can switch an archive to indefinite retention. Older items without a deadline remain until restored or manually purged. Permanent removal and clearing backups require a separate confirmation. The app cannot recover a purged backup.
5. To restore, make the original project or agent visible and leave its target location free. The app refuses to overwrite another installation. Back up important files independently before uninstalling or cleaning app data.

## 简体中文

应用读取 `SKILL.md`、锁文件和安装目录来生成清单。比较与备份时需要读取文件内容。Skill 可能包含脚本或凭据，请先确认来源，只添加可信项目。

| 用途 | Windows | macOS |
| --- | --- | --- |
| 设置和补装撤销记录 | `%APPDATA%\SkillDock` | `~/Library/Application Support/SkillDock` |
| 活动记录和已移除备份 | `%LOCALAPPDATA%\SkillDock` | `~/Library/Application Support/SkillDock` |
| CLI 缓存和更新临时备份 | `%LOCALAPPDATA%\SkillDock` | `~/Library/Caches/SkillDock` |

各个存储位置独立判断。新目录尚不存在时，可以沿用同一位置原来的 `Skill Watch` 普通目录。启动时不会迁移或删除原文件。升级前先退出旧应用。

- `settings.json` 保存扫描路径、已排除项目、选中的 Agent 和应用偏好。
- `history/` 明文保存名称、末级目录名、结果、数量、时间和短提交号。当前文件和上一份各限 4 MiB，界面最多展示 1000 条。记录供本机复盘，用户可修改文件，不具备防篡改能力。
- `repairs/` 保存补装前的单条安装记录和文件校验值，可能涉及私有仓库地址。
- `removed/` 保存可恢复的备份。Windows 新备份内容由当前账号的 DPAPI 保护，名称、路径和日期仍然可读。旧版备份、更新临时备份和 Mac 移除备份未额外加密。
- Git 下载和更新暂存使用系统临时目录。应用会尝试清理，中断或回滚失败时可能保留恢复文件。请勿分享这些目录。

### 联网与凭据

首次检查可能通过 npm 缓存 `skills@1.10.1`。检查会连接对应 Git 仓库，并对 CLI 设置 `DO_NOT_TRACK=1`。用户主动更新时沿用官方 CLI 的审计和遥测设置。Git 可能使用当前账号的凭据管理器与地址改写规则。分享屏幕、截图和命令输出前请检查隐私内容。

默认提供 GitHub.com、GitLab.com 的 HTTPS 来源链接。使用自建 GitLab 时，可在启动应用的环境中设置 `SKILLDOCK_TRUSTED_HOSTS`，填写以逗号分隔的完整主机名，例如 `gitlab.example.org`，再重启应用。此设置只控制可点击的链接，不限制 Git 检查的来源。

桌面模式默认不启动 HTTP 面板。显式使用 `-web` 时只监听回环地址，接口有会话令牌和来源校验。请勿将端口暴露给其他机器。

### 数据恢复

1. 更新前核对预览版本并备份识别出的个人文件，写入时跳过这些文件，缺失时还原，完成前逐字节核实。发现同时编辑会停止更新。若回滚未完成，请保留界面提示的恢复路径。
2. 补装只允许在空目录或新目录中执行。先确认项目是否使用稀疏检出。补装后文件和对应锁条目未改动时可撤销。
3. 移除扫描目录只调整设置。移除 Skill 还可能改动安装记录。移除独立链接会保留源目录，其他指向已移除安装的链接可能暂时失效。目录超过 32 MiB、包含内部链接或独立 Git 仓库时，应用会停止自动移除。
4. 默认备份 30 天，应用启动时及运行期间每小时检查到期项。到期前可改为长期保留。旧版没有期限的备份继续保留。永久移除和清空备份均需再次确认，清理后应用无法恢复。
5. 恢复前请确保对应项目或 Agent 仍在扫描范围内，原位置没有其他安装。卸载或清理应用数据前请另行备份重要文件。
