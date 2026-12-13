<p align="center">
  <img src="frontend/public/assets/skilldock.png" width="84" alt="SkillDock 图标">
</p>
<h1 align="center">SkillDock</h1>
<p align="center"><strong>集中管理 Skill，更新前看清差异，保留个人配置。</strong></p>
<p align="center">适用于 Windows 和 macOS，支持管理通过 <a href="https://github.com/vercel-labs/skills"><code>npx skills</code></a> 安装的 Skill。</p>
<p align="center">
  <a href="#下载与运行">下载</a> ·
  <a href="#第一次检查">快速上手</a> ·
  <a href="#更新前先看差异">更新与配置保护</a> ·
  <a href="docs/privacy.md#简体中文">隐私</a> ·
  <a href="#构建与贡献">参与贡献</a> ·
  <a href="README.en.md">英文版</a>
</p>

同一个 Skill，Claude Code、Cursor 和 Codex 用的是共享文件，还是各自的副本？SkillDock 把用户共享、Agent 专属和项目级安装列在一起。选中一个 Skill，就能看到它装在哪里、来自哪个仓库、最近由谁提交，以及这次更新会改动哪些文件。

![SkillDock 汇总用户共享、Agent 专属和项目级 Skill，右侧展示所选安装信息](docs/images/overview.png)

*截图使用示例数据。*

## 下载与运行

**[v0.11.0 预览版](https://github.com/tsingchan/skilldock/releases/tag/v0.11.0)**

| 平台 | 下载 | 启动方式 |
| --- | --- | --- |
| Windows x64 | [下载免安装版](https://github.com/tsingchan/skilldock/releases/download/v0.11.0/SkillDock-0.11.0-windows-amd64.zip) | 解压后双击 `SkillDock.exe` |
| macOS 12 及以上（Apple 芯片和 Intel） | [下载通用版](https://github.com/tsingchan/skilldock/releases/download/v0.11.0/SkillDock-0.11.0-macos-universal.zip) | 解压后将 `SkillDock.app` 拖到「应用程序」 |

Windows 预览版尚未签名，依赖 [WebView2](https://developer.microsoft.com/microsoft-edge/webview2/)，Windows 11 通常已自带。macOS 预览版使用系统 WebKit，采用临时签名，尚未通过 Apple 公证，仍需在 Mac 上验证实际交互。系统可能阻止首次运行，请遵循所在组织的软件使用规定。

<details>
<summary>如何校验下载包？</summary>

在下载目录中运行对应命令，将结果与 [SHA256SUMS.txt](https://github.com/tsingchan/skilldock/releases/download/v0.11.0/SHA256SUMS.txt) 中同名文件的校验值对比。

```powershell
# Windows PowerShell
Get-FileHash .\SkillDock-0.11.0-windows-amd64.zip -Algorithm SHA256
```

```sh
# macOS 终端
shasum -a 256 SkillDock-0.11.0-macos-universal.zip
```

</details>

**从 Skill Watch 升级时，请先退出旧版。** 同一位置还没有新的 SkillDock 数据目录时，应用会沿用原来的文件夹。详见[数据存放位置](docs/privacy.md#简体中文)。

## 第一次检查

**只看本机清单和 Skill 介绍，可以直接打开应用。** 要检查更新、查看差异或执行更新，请先安装 [Git](https://git-scm.com/downloads) 和附带 npm 的 [Node.js](https://nodejs.org/zh-cn/download) 22.20.0 或更高版本，建议选择长期支持版。使用私有仓库时，本机 Git 需要有对应的访问权限。

1. 在「应用设置 → 运行环境」核对工具。首次使用时，应用会通过 npm 把固定版本的 `skills@1.10.1` 下载到本机缓存。安装缺失工具后，请完全退出并重新打开应用。
2. 应用读取 `~/.agents/skills` 下的共享安装及用户锁文件。默认选择 Claude Code、Cursor 和 Codex。在「按 Agent 查看 → 管理」中可选 79 种 Agent 目录规则。关联关系按目录与链接识别，实际加载哪些 Skill 由 Agent 决定。
3. 点击「项目扫描目录」旁的 **+**，选择可信的项目或上级工作区。应用查找其中的 `skills-lock.json` 和 Skill 目录。移除目录需要确认，只改变扫描范围，保留磁盘文件。
4. 打开「有更新」，选中一份安装，点击「查看差异」。核对范围、路径与版本后再确认。点击本地路径旁的文件夹图标，可在资源管理器或 Finder 中打开它。

要安装新的 Skill，请使用[官方命令行工具](https://github.com/vercel-labs/skills)。安装后点击「检查更新」，即可在清单中看到扫描范围内新增的 Skill。如果安装记录仍然有效，但本机缺少文件，可以先预览补装方案。

## 更新前先看差异

![查看更新涉及的提交、文件清单与逐行差异](docs/images/diff.png)

- **区分安装范围。** 同名的独立副本分别维护。指向同一份文件的 Agent 会共享变更。应用核实文件差异后才显示可更新。仓库里其他目录的新提交不一定影响当前 Skill。
- **保留个人配置。** 如果你把 `config.example.yaml` 复制成了 `config.yaml`，更新前可以核对备份清单。确认后，应用先备份个人文件，再到临时目录下载并校验新版本。写入时会跳过受保护的文件，完成后逐字节核对，缺失的文件会从备份还原。
- **遇到冲突。** 原始版本无法核实、更新将覆盖本机编辑的代码等情况，会在「需关注」显示原因。成功更新后无法在应用里一键降级，请自行备份重要资料。在终端直接执行的更新不受 SkillDock 保护。
- **仅有安装记录。** Git 稀疏检出可能有意省略目录。确认补装前可查看目标目录、文件清单和锁文件变动。补装的上游版本可能比原来新。补装文件和对应记录未再变动时，可以撤销。
- **移除与恢复。** 移除前须确认安装范围或对应记录。备份默认保留 30 天，也可长期保留或额外确认后永久移除。原位置可用时，可从「已移除」恢复。详见[恢复规则](docs/privacy.md#简体中文)。

## 检查和复盘

启动时检查一次，默认每轮结束 1 小时后再次检查。可选择 30 分钟、1、2、4、8 小时，或仅启动时与手动检查。定时检查会合并同一仓库和分支的版本查询。应用不会定时自动安装更新。

打开「桌面提醒」，按需启用「关闭后驻留」。单项提醒可查看对应 Skill，多项提醒可打开待更新清单。通知受系统权限影响。默认点窗口关闭按钮会退出，也可以使用左下角「退出应用」或托盘菜单退出。

![活动记录按日期显示检查和用户操作，右侧展示每个 Skill 的结果](docs/images/activity.png)

想知道上次检查发现了什么，或昨天更新过哪个 Skill？打开「活动记录」，按日期、Skill、项目或操作筛选，就能回看当时的状态、变动文件数、短提交号和失败原因。通过终端安装的 Skill 会在下次检查时标为「新发现」，应用无法判断是谁执行了外部操作。

## 隐私与信任

请只添加可信目录。检查会联系安装记录中的仓库，认证由本机 Git 处理。设置、备份和限量保留的活动记录保存在本机。可选浏览器模式只监听本机回环地址。有关遥测、自建 GitLab、备份加密与存储位置，参阅[隐私和数据说明](docs/privacy.md#简体中文)。

## 构建与贡献

技术栈为 Go、Wails v3、React 和 TypeScript。安装 Go 1.26 并允许下载所需工具链，准备 Node.js 24 和 Git，在仓库根目录执行 `npm ci --prefix frontend`。

| 平台 | 构建命令 |
| --- | --- |
| Windows · PowerShell 7 | `.\scripts\project.ps1 package` |
| macOS · Xcode 命令行工具和 Python 3.9+ | `python3 scripts/build_macos.py` |

产物位于 `dist/`。参阅[开发测试说明](docs/development.md#简体中文)、[贡献指南](CONTRIBUTING.md)和[更新记录](CHANGELOG.md)。

[提交问题或建议](https://github.com/tsingchan/skilldock/issues/new/choose) · [私下报告安全问题](SECURITY.md) · [社区行为准则](CODE_OF_CONDUCT.md)

## 许可证

[MIT](LICENSE) © 2026 tsingchan 和 SkillDock 贡献者。另见[第三方许可声明](THIRD_PARTY_NOTICES.md)。SkillDock 是独立开源项目。
