# CommBox v1.1.2 正式发布验收记录

- 目标版本：CommBox v1.1.2
- VirtualCOM：保持独立版本 v0.2.3
- SQLite：v1.6.0 / Schema v2
- 产品代码初始验证提交：`003046d747abb8e87553737935dfa28d40ec2b2b`
- 发布门控修复提交：`d0e62a10d20fa7176d085f4730588377584e69de`
- 诊断报告修复提交：`6ed800ede982423d6a73027c488923cb0f92cbc3`
- PR #15 Squash 合并提交：`5425709bc4a5667bdbce6bd34e82316af1479a4c`（2026-12-07 07:11:55 UTC）
- PR：[#15](https://github.com/xiaolengWangWang/serial-tool/pull/15)，Closed / Merged；64 个开发提交以一个 Squash commit 合入，26 个变更文件
- 产品代码 PR #15 合并提交：`5425709bc4a5667bdbce6bd34e82316af1479a4c`
- 文档 PR #16 合并提交：`0951f98813cce48edff1f5a8f0e73f4f0524c240`（2026-12-07 08:11:19 UTC，3 个 Markdown 文件）
- PR #17 合并提交：`f9474f507351dab67b18f23df61c5d65ab9ce8b4`（2026-12-07 08:22:25 UTC，3 个 Markdown 文件）
- PR #19 P2 修复合并提交：`2ac2843206278d9945347d6326fd1a2a5af75c5d`（被动断开会话收尾、旧连接回调 epoch 隔离、诊断 ZIP 独占复制回退）
- PR #20 验收文档同步合并提交：`6d25795beb62abbe7340b9cae9104daa1d5f922e`
- PR #21 候选分支同步合并提交：`4327ec7d437d941a1c8f6ac4239110e762048602`
- PR #23 两项后续 P2 修复合并提交：`d9a12ca4ef2de0cd7df2dacfeab4d9f68a37e402`（Windows TCP 重连 UI 状态、SQLite 管理卷原子发布）
- PR #24 将最新 main 同步至正式候选分支，合并提交：`9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`
- 正式候选分支：`release/commbox-v1.1.2`，当前分支 HEAD / 最新候选构建提交 `1198d80665a02e0f6d8743f6b4797ba7161e7272`；该提交相对产品代码基线 `9d6ac76ddf9e` 仅变更两份验收 Markdown，未改变产品代码。
- PR #19 的两条 P2 线程及 PR #23 的两项后续 P2 线程均已回复并解决；Codex 独立代码复核完成且无新增发现。现场验收和正式发布门控仍未完成
- 正式 Tag：未创建
- GitHub Release：未发布

> 本记录区分自动化验收、构建产物静态检查和现场人工验收。CI 通过不代表 GUI、真实串口或现场硬件验收通过。

## 自动化验收

| 工作流 | Run ID | 结果 |
| --- | ---: | --- |
| CommBox CI Push（Windows 2025 / Ubuntu 24.04） | 47762630444 | 通过 |
| CommBox CI PR（Windows 2025 / Ubuntu 24.04） | 47762639068 | 通过 |
| SQLite v1.6.0 PR（Windows / macOS / Linux Race / Linux Throughput） | 47762639065 | 通过 |
| Build and release Push（五平台 + Race Detector） | 47762630461 | 通过 |
| Build and release PR（Windows AMD64 构建） | 47762639062 | 通过（PR 事件下 Race 按条件跳过） |
| CommBox CI main 合并后（Windows 2025 / Ubuntu 24.04） | 47769883124 | 通过 |
| CommBox CI release 分支 Push（Windows 2025 / Ubuntu 24.04） | 47770970956 | 通过 |
| Build and release release 分支 Push（五平台 + Race） | 47770970981 | 通过；Android / Release 按 push 事件安全跳过 |
| CommBox CI 最新候选分支 Push（Windows 2025 / Ubuntu 24.04） | 47771764483 | 通过 |
| CommBox CI 文档 PR（Windows 2025 / Ubuntu 24.04） | 47771770931 | 通过 |
| SQLite v1.6.0 文档 PR（Windows / macOS / Linux Race / Linux Throughput） | 47771770891 | 通过 |
| Build and release 最新候选分支 Push（五平台 + Race） | 47771764398 | 通过；Android / Release 按 push 事件安全跳过 |
| Build and release 文档 PR（Windows x64 预览构建） | 47771770916 | 通过；Race / Android / Release 按 PR 事件条件跳过 |
| PR #16 最新提交 CommBox CI（Windows / Ubuntu） | 47776752532 | 通过 |
| PR #16 最新提交 SQLite CI（Windows / macOS / Linux Race / Throughput） | 47776752422 | 通过 |
| PR #16 最新提交 Build and release（Windows 预览） | 47776752411 | 通过；Race / Android / Release 按 PR 事件条件跳过 |
| PR #16 合并后 main CI（Windows / Ubuntu） | 47778072553 | 通过 |
| PR #17 合并后 main CI（Windows / Ubuntu） | 47779749288 | 通过 |
| release 分支同步后 CommBox CI（Windows / Ubuntu） | 47780191735 | 通过 |
| release 分支同步后 Build and release（五平台 + Race） | 47780191796 | 通过；Android / Release 按 push 事件安全跳过
| PR #19 P2 修复 CommBox CI（Windows / Ubuntu） | 47801636321 | 通过 |
| PR #19 P2 修复 Build and release PR 检查 | 47801636360 | 通过；PR 事件下正式 Release Job 跳过 |
| PR #19 P2 修复 SQLite v1.6.0 CI（Windows / macOS / Linux Race / Throughput） | 47801639570 | 通过 |
| PR #20 合并后 main CommBox CI（Windows / Ubuntu） | 47805149272 | 通过 |
| PR #21 合并后候选分支 CommBox CI（Windows / Ubuntu） | 47805226823 | 通过 |
| PR #21 合并后候选分支 Build and release（五平台 + Linux Race） | 47805226852 | 通过；Android / 正式 Release 按 push 事件安全跳过
| PR #23 P2 修复 CommBox CI（Windows / Ubuntu） | 47808668404 | 通过 |
| PR #23 P2 修复 Build and release PR 检查 | 47808668458 | 通过；PR 事件下正式 Release Job 跳过 |
| PR #23 SQLite v1.6.0 CI（Windows / macOS / Linux Race / Throughput） | 47808668484 | 通过 |
| PR #23 合并后 main CommBox CI（Windows / Ubuntu） | 47810061003 | 通过 |
| PR #24 合并后候选分支 CommBox CI（Windows / Ubuntu） | 47810780803 | 通过 |
| PR #25 合并后候选分支 CommBox CI（Windows / Ubuntu） | 47815242169 | 通过 |
| PR #25 合并后候选分支 Build and release（五平台 + Linux Race Detector） | 47815242184 | 五个平台构建及 Linux Race Detector 全部通过；Android / 正式 Release 按 push 事件条件跳过 |

自动化回归覆盖：
- `EngineStore.Close` 在 Recorder 超时后可再次关闭。
- Sidecar 写入失败时保留数据库和 Lease；写入条件恢复后可重试关闭（Unix 专项测试）。
- Sidecar 已持久化但 Lease 清理失败时，重试不会重复生成 Sidecar（Unix 专项测试）。
- Sidecar v2 内容被篡改时 SHA-256 校验拒绝恢复。
- Sidecar v1 仍可显式恢复，但返回 `checksum_verified=false` 并附带未验证警告。
- Sidecar 写入上限、超限拒绝和临时文件清理；写入端和恢复端使用同一 256 MiB 上限常量。
- 诊断 ZIP 不为 SQLite 分卷输出未计算的 SHA-256 状态；Sidecar 摘要保留实际 SHA-256 校验结果。
- 生产 50 MiB 阈值连续切卷、跨卷查询、归档链与失败批次恢复回归。
- Windows、Linux、macOS 全量测试；Linux Race Detector；Go Vet；SQLite 吞吐和 UID 基准。

**仍未完成的自动化项：** 四种正式发布 scope（`windows`、`windows-android`、`desktop`、`all`）尚未分别通过 workflow_dispatch 实际演练。目前只完成工作流条件和 Job 依赖的代码复核，不将静态检查等同于四种 scope 的运行验收。

## 发布门控审查

第一轮 26 文件 Diff 审查发现 P1：Windows Build 阶段曾在最终发布门控之前创建正式 Tag。已在提交 `d0e62a10` 修复：Build 阶段仅生成候选安装包；正式 Tag 由最终 Release Job 在 Build、Race、对应 Android Job 和 `hardware_acceptance_confirmed=true` 全部满足后创建。新提交的五平台构建和 Race 已通过。

第二项诊断报告问题：分卷报告原先输出固定为 false、但并未计算的 `checksum_verified` 字段，容易误导验收人员。已在 `6ed800e` 删除该字段并增加回归断言；只有 Sidecar 报告保留真实 SHA-256 校验状态。诊断导出对 Sidecar 采用 64 MiB 读取上限，超过时报告警告；显式恢复端仍保留 256 MiB 上限。`6ed800e` 对应 CommBox CI、SQLite CI、五平台构建及 Race 全部通过。

合并后复核：PR #23 的两项 P2 修复已合并 main，PR #24 将修复同步至正式候选分支，产品代码基线为 `9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`。PR #25 仅更新两份验收 Markdown，已合并候选分支，合并提交 `1198d80665a02e0f6d8743f6b4797ba7161e7272`；与 `9d6ac76` 比较仅变更两份文档，未改变产品代码。PR #25 Codex 文档审查无新增发现。合并后 CommBox CI Run `47815242169` 的 Windows / Ubuntu 通过；Build and release Run `47815242184` 的 Windows x64、macOS Intel / Apple Silicon、Linux AMD64 / ARM64 五个平台构建及 Linux Race Detector 全部通过。正式 Tag `v1.1.2` 和 GitHub Release 均不存在。

## 五平台 Actions 构建产物

来源：Build and release Push Run [`47815242184`](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47815242184)，构建提交 `1198d80665a02e0f6d8743f6b4797ba7161e7272`。该提交相对产品代码基线 `9d6ac76ddf9e` 仅增加两份验收文档；产品代码未变。本轮 Windows x64、macOS Intel、macOS Apple Silicon、Linux AMD64、Linux ARM64 五个平台构建和 Linux Race Detector 均成功。macOS 两个 Job 均完成 DMG 原生挂载、App 内容、Applications 链接、Info.plist 版本和 codesign 验证。Android Job 按 push 事件条件跳过，正式 Release Job 未运行。

五个外层 Artifact ZIP 均已下载：本地 SHA-256 与 GitHub Artifact Digest 一致，ZIP CRC 全部通过。

| 平台 | Artifact ID | 大小（bytes） | Artifact ZIP SHA-256 |
| --- | ---: | ---: | --- |
| Windows x64 | 16057369325 | 23530215 | `2368b73af7788fbbfa1777e5e2c328e9b6b50b4ecb81af4f330d8b86fb70d7f0` |
| macOS Intel | 16058110545 | 5960146 | `e28f15f479c258c2f9ff8bf5a8c5043498167c817e2731c560cd912a0e53eca3` |
| macOS Apple Silicon | 16056773496 | 5502931 | `db6a9d6867916b994dfe65587768e82f8da6c3fb5f3037c136470042e55850c1` |
| Linux AMD64 | 16055904389 | 7940388 | `d4977b2545fca163b4c1e320ae14a71d675b305413779c86ebdbfaa96588e84f` |
| Linux ARM64 | 16056254011 | 7489002 | `1af8310bd78153faa792ea7330ee90f4151c5b4634be5bf93bc90d2ff88d86ad` |

产物内容复核：

- **Windows x64**：完整包和 GUI 包内层 ZIP CRC 均通过；完整包 7 项、GUI 包 5 项 `SHA256SUMS.txt` 均逐文件匹配。CommBox GUI / CLI 和 VirtualCOM GUI / CLI 均为 PE x64（machine `0x8664`）。CommBox GUI / CLI 的 Go 构建元数据指向提交 `1198d80665a0`，`vcs.modified=false`，依赖 `modernc.org/sqlite v1.60.1`；VirtualCOM 保持独立模块版本 `v0.0.0-20261002012444-609217e3e6aa`。ZIP 内中文文件名 UTF-8 标志正确，内部清单无缺项。
- **Linux AMD64 / ARM64**：两个 tar.gz 均可正常读取，包含对应架构 ELF 二进制和 `CommBox-Manual.md`；架构分别为 x86-64 / AArch64。Go 构建元数据指向提交 `1198d80665a0`，`vcs.modified=false`，Go 版本为 1.26.0，SQLite 驱动为 `modernc.org/sqlite v1.60.1`；AMD64 在当前检查环境执行 `-version` 返回 `1.1.2`。ARM64 在 x86-64 检查环境仅核对 ELF 架构和构建元数据，未在本机执行 ARM64 二进制。
- **macOS Intel**：Job `146615633625` 成功；DMG 的 UDIF `koly` trailer 正确，原生 macOS Runner 完成镜像验证、只读挂载、App 主程序可执行性、Applications 链接、Info.plist 版本一致性和 `codesign --verify --deep --strict` 检查。
- **macOS Apple Silicon**：Job `146615634198` 成功；原生 macOS Runner 完成 DMG 验证、只读挂载、App 主程序可执行性、Applications 链接、Info.plist 版本一致性和 `codesign --verify --deep --strict` 检查；Artifact `16056773496` 已生成。
- **签名状态**：macOS 当前为 ad-hoc 签名，尚未进行 Apple 公证。
- **发布清单**：Windows 包内已有各自的 SHA-256 清单；正式 Release 的统一跨平台 `SHA256SUMS.txt` 尚未生成。

上一轮候选提交 `9d6ac76` / Run `47810780705` 的产物已被本轮 `1198d806` 构建取代，不应再作为本次最新候选附件。当前五个已下载 Artifact 均来自 Run `47815242184`，是 Actions 候选附件，不是正式 GitHub Release。

## Windows 实机验收

- [ ] Windows 10/11 x64 安装包解压与首次启动
- [ ] CommBox GUI 主窗口、工作区、串口和 TCP/UDP 页面检查
- [ ] 真实串口 TX/RX loopback
- [ ] 断线、拔插、重连及异常恢复
- [ ] 软件内更新 SHA256 校验、升级与失败回滚
- [ ] SQLite 数据目录、卷轮换、数据库管理和诊断包导出

## macOS 实机验收

- [ ] Apple Silicon DMG 实机挂载、安装、启动与卸载
- [ ] Intel DMG 实机挂载、安装、启动与卸载
- [ ] GUI 工作区、首次启动和串口权限检查
- [ ] 对应 USB/串口设备 TX/RX loopback
- [ ] 断线与重连验证

## SQLite v1.6.0 现场存储验收

- [ ] 现场连续运行至少一小时，跨越多个 50 MiB 分卷
- [ ] 现场切卷期间写入无丢失、无重复
- [ ] 现场跨卷查询按时间顺序返回完整数据
- [ ] 现场 gzip 归档解压与 SHA256 清单校验
- [ ] 真实失败批次 Sidecar 人工恢复演练，核对已提交跳过、缺失事件补入和原文件保留
- [ ] 诊断包真实数据脱敏检查，不包含原始载荷、密码、AI 凭据或数据库文件
- [ ] 诊断包完整性验证与恢复演练
- [ ] 旧版不兼容数据库保持原样，不自动迁移、覆盖或删除
- [ ] 参考硬件性能复测

## 正式发布控制

- [ ] 独立代码审查完成
- [ ] 必需的 Windows / macOS GUI、真实串口和现场存储验收证据归档
- [ ] 四种发布 scope 的 workflow_dispatch 门控演练完成
- [ ] 发布负责人确认全部必需验收项

PR #24 已将包含 PR #23 两项 P2 修复的最新 main 同步至 `release/commbox-v1.1.2`，产品代码基线为 `9d6ac76ddf9e`。PR #25 仅修改两份验收文档并已合并候选分支，当前分支 HEAD 为 `1198d80665a02e0f6d8743f6b4797ba7161e7272`。合并后五个平台候选构建和 Linux Race Detector 已通过；候选分支 push 不会创建 Tag 或 Release。正式发布仍须完成四种 scope 演练、独立发布审查及全部必需现场验收，并由发布负责人明确授权；最终发布工作流还必须同时满足 `publish=true` 与 `hardware_acceptance_confirmed=true`。


## PR #19 / #20 / #21 / #23 / #24 / #25：修复、候选分支同步与验收文档更新

- **PR #19**：[#19](https://github.com/xiaolengWangWang/serial-tool/pull/19)，合并提交 `2ac2843206278d9945347d6326fd1a2a5af75c5d`。修复被动断开会话收尾、旧连接回调 epoch 隔离，以及诊断 ZIP 硬链接不可用时的独占复制回退。
- **PR #20**：[#20](https://github.com/xiaolengWangWang/serial-tool/pull/20)，验收文档同步合并提交 `6d25795beb62abbe7340b9cae9104daa1d5f922e`。
- **PR #21**：[#21](https://github.com/xiaolengWangWang/serial-tool/pull/21)，候选分支同步合并提交 `4327ec7d437d941a1c8f6ac4239110e762048602`。
- **PR #23**：[#23](https://github.com/xiaolengWangWang/serial-tool/pull/23)，后续两项 P2 修复合并提交 `d9a12ca4ef2de0cd7df2dacfeab4d9f68a37e402`：Windows UI 将 `StateReconnecting` 视为仍有效、可主动断开的连接会话；SQLite 管理卷仅允许硬链接原子发布，硬链接不可用时 fail closed；`O_EXCL` 复制回退仅保留给已完成的诊断包导出。
- PR #23 新增 Windows 重连状态和 SQLite 管理卷原子发布回归测试；Windows / Ubuntu CI、SQLite Windows / macOS / Linux Race / Throughput 和 Windows 构建检查通过。Codex 独立代码复核完成且无新增发现；PR #19 / #23 的四条 P2 审查线程均已回复并解决。
- **PR #24**：[#24](https://github.com/xiaolengWangWang/serial-tool/pull/24)，将最新 main 同步到 `release/commbox-v1.1.2`，合并提交 `9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`。
- PR #24 合并后 CommBox CI Run `47810780803` 和 Build and release Run `47810780705` 均通过；PR #25 文档合并后 CommBox CI Run `47815242169`、Build and release Run `47815242184` 均通过，后者五个平台构建及 Linux Race Detector 全部通过。
- 正式候选分支当前 HEAD 为 `1198d80665a02e0f6d8743f6b4797ba7161e7272`；产品代码基线仍为 `9d6ac76ddf9e`，PR #25 只合并两份 Markdown 验收文档。五个平台最新 Artifact 均来自 Run `47815242184`，本地 SHA-256 与 GitHub Digest 一致，ZIP CRC 全部通过。
- 正式 Tag `v1.1.2` 未创建，GitHub Release 未发布。Windows / macOS 实机 GUI、真实串口 loopback、现场小时级存储压力、人工 Sidecar 恢复演练、四种 workflow_dispatch scope 演练和发布负责人正式验收仍未完成；CI 通过不替代这些验收。


## 2026-12-07 最新候选复验记录（构建提交 1198d806）

本节为最新状态，取代本文较早候选分支、旧 Artifact 和旧 CI Run 的“最新状态”表述。

### PR #23 / PR #24 / PR #25

- PR [#23](https://github.com/xiaolengWangWang/serial-tool/pull/23) 已合并 main，提交 `d9a12ca4ef2de0cd7df2dacfeab4d9f68a37e402`。修复 Windows TCP 自动重连期间 UI 错误清除连接状态的问题，并新增状态回归测试。
- SQLite 管理卷发布仅允许硬链接原子发布；硬链接不可用时 fail closed，不复制到最终 `.sqlite3` 文件名。诊断 ZIP 的 `O_EXCL` 独占复制回退单独隔离；新增管理卷原子发布回归测试。
- PR #23 的 Windows / Ubuntu 完整 CI、SQLite Windows / macOS / Linux Race / Throughput、Windows 构建及独立 Codex 代码审查均通过；审查无新增发现。PR #19 对应的两条 P2 review thread 已回复并解决。
- PR [#24](https://github.com/xiaolengWangWang/serial-tool/pull/24) 已将 main 同步到 `release/commbox-v1.1.2`，产品代码基线为 `9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`。
- PR [#25](https://github.com/xiaolengWangWang/serial-tool/pull/25) 仅更新两份 Markdown 验收文档，已合并候选分支，合并提交及当前 HEAD 为 `1198d80665a02e0f6d8743f6b4797ba7161e7272`；与产品代码基线比较只改变两份文档。
- PR #24 合并后 CommBox CI Run `47810780803` 和 Build and release Run `47810780705` 均通过；PR #25 文档合并后 CommBox CI Run `47815242169`、Build and release Run `47815242184` 均通过，后者五个平台构建及 Linux Race Detector 全部通过。

### 最新五平台候选 Artifact

五个 Artifact 均来自 Run `47815242184`，构建提交为 `1198d80665a02e0f6d8743f6b4797ba7161e7272`。该提交相对产品代码基线 `9d6ac76ddf9e` 只增加验收文档。五个外层 ZIP 均已下载；本地计算的 SHA-256 与 GitHub Artifact Digest 完全一致，ZIP CRC 全部通过。

| 平台 | Artifact ID | 大小（bytes） | SHA-256 |
| --- | ---: | ---: | --- |
| Windows x64 | 16057369325 | 23530215 | `2368b73af7788fbbfa1777e5e2c328e9b6b50b4ecb81af4f330d8b86fb70d7f0` |
| macOS Intel | 16058110545 | 5960146 | `e28f15f479c258c2f9ff8bf5a8c5043498167c817e2731c560cd912a0e53eca3` |
| macOS Apple Silicon | 16056773496 | 5502931 | `db6a9d6867916b994dfe65587768e82f8da6c3fb5f3037c136470042e55850c1` |
| macOS Apple Silicon | 16057335536 | 5503188 | `d71501e53a3dfef3b4f1e000b4e5f48502d57ebe2599ce28897029dd12077d31` |
| Linux AMD64 | 16055904389 | 7940388 | `d4977b2545fca163b4c1e320ae14a71d675b305413779c86ebdbfaa96588e84f` |
| Linux ARM64 | 16056254011 | 7489002 | `1af8310bd78153faa792ea7330ee90f4151c5b4634be5bf93bc90d2ff88d86ad` |

- Windows 外层 ZIP 可正常解压，内部完整包和 GUI 包均存在。
- Linux AMD64 / ARM64 外层 ZIP 可正常解压，均包含对应架构 tar.gz、独立二进制和手册。
- macOS Intel / Apple Silicon 外层 ZIP 可正常解压，分别包含对应 DMG；两种 DMG 均由原生 macOS Runner 完成镜像验证、只读挂载、App 内容和版本检查及 codesign 检查。
- 本轮已重新核验五个外层 ZIP 的 SHA-256 与 CRC；Windows 完整安装包 7 项、GUI 包 5 项内部 `SHA256SUMS.txt` 均逐文件匹配。Linux AMD64 / ARM64 ELF 架构分别为 x86-64 / AArch64，Go 构建版本为 1.26.0，SQLite 驱动为 `modernc.org/sqlite v1.60.1`，源码 revision 指向 `1198d80665a0`；AMD64 执行 `-version` 返回 `1.1.2`，ARM64 未在 x86-64 检查环境执行。两个 macOS DMG 均由原生 Runner 完成只读挂载、App 内容、版本及 codesign 验证。
- macOS 仍为 ad-hoc 签名，尚未 Apple 公证。候选附件不是正式 GitHub Release；统一跨平台 `SHA256SUMS.txt` 尚未生成。

### 正式发布状态与未完成门槛

- 正式 Tag `v1.1.2`：未创建；GitHub Release：未发布。
- 尚未完成：Windows / macOS 实机 GUI、真实串口 TX/RX loopback、现场小时级存储压力、人工 Sidecar 恢复演练、诊断包现场脱敏检查、四种 workflow_dispatch scope（`windows`、`windows-android`、`desktop`、`all`）实际演练、独立发布审查批准。
- CI 和候选包静态检查不能代替现场验收。正式发布须由发布负责人明确授权，并满足 `publish=true` 与 `hardware_acceptance_confirmed=true` 门控。
