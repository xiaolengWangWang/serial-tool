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
- 正式候选分支：`release/commbox-v1.1.2`，最新候选构建源码提交 `9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`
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
| PR #24 合并后候选分支 Build and release（五平台 + Linux Race Detector） | 47810780705 | 五个平台构建及 Linux Race Detector 全部通过；Android / 正式 Release 按 push 事件条件跳过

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

合并后复核：PR #15 产品代码、PR #19 和 PR #23 后续 P2 修复、PR #16 / #17 / #20 验收文档均已合并 main。PR #23 合并提交为 `d9a12ca4ef2de0cd7df2dacfeab4d9f68a37e402`；其 Windows / Ubuntu CI、SQLite Windows / macOS / Linux Race / Throughput 和 Windows 构建检查均通过，Codex 独立复核无新增发现。PR #24 将 main 同步至 `release/commbox-v1.1.2`，候选分支合并提交为 `9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`。候选分支 CommBox CI Run `47810780803` 的 Windows / Ubuntu 均通过；Build and release Run `47810780705` 的 Windows x64、macOS Intel、macOS Apple Silicon、Linux AMD64 / ARM64 五个平台构建和 Linux Race Detector 均通过。macOS Apple Silicon Job `146609243694` 已完成 DMG 挂载、App 内容 / 版本 / codesign 验证并上传 Artifact。PR #19 / #23 两轮 P2 review threads 已全部回复并解决。正式 Tag `v1.1.2` 和 GitHub Release 均不存在。

## 五平台 Actions 构建产物

来源：Build and release Push Run [`47810780705`](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47810780705)，源码提交 `9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`。本轮 Windows x64、macOS Intel、macOS Apple Silicon、Linux AMD64、Linux ARM64 五个平台构建均已成功，Linux Race Detector 通过。macOS Apple Silicon Job `146609243694` 已完成 DMG 原生挂载、App 可执行文件、Applications 链接、Info.plist 版本和 codesign 验证，并生成 Artifact。Android Job 按 push 事件条件跳过，正式 Release Job 未运行。

五个外层 Artifact ZIP 均已下载：本地 SHA-256 与 GitHub Artifact Digest 一致，ZIP CRC 全部通过。

| 平台 | Artifact ID | 大小（bytes） | Artifact ZIP SHA-256 |
| --- | ---: | ---: | --- |
| Windows x64 | 16056630318 | 23530118 | `781bda5f0f449212a50f400f99165a1ceead37d83a67e707b93b82d6c054eeec` |
| macOS Intel | 16055448757 | 5959677 | `62f1e27ffaa72d9974580d9e97948bcd5b466396fb85bf8735f7246b64601a72` |
| macOS Apple Silicon | 16057335536 | 5503188 | `d71501e53a3dfef3b4f1e000b4e5f48502d57ebe2599ce28897029dd12077d31` |
| Linux AMD64 | 16055676258 | 7940287 | `05ebb486ca074d520f787831d327115012c0a5f4f28aa7d86353816489ed5fac` |
| Linux ARM64 | 16055373639 | 7488931 | `75d13b07569fdfa36acfa4541172e5dd7dd91bb51624c83156b851d73043a46d` |

产物内容复核：

- **Windows x64**：完整包和 GUI 包内层 ZIP CRC 均通过；完整包 7 项、GUI 包 5 项 `SHA256SUMS.txt` 均逐文件匹配。CommBox GUI / CLI 和 VirtualCOM GUI / CLI 均为 PE x64（machine `0x8664`）。CommBox GUI / CLI 的 Go 构建元数据指向提交 `9d6ac76ddf9e`，`vcs.modified=false`，依赖 `modernc.org/sqlite v1.60.1`；VirtualCOM 保持独立模块版本 `v0.0.0-20261002012444-609217e3e6aa`。ZIP 内中文文件名设置 UTF-8 标志，使用 UTF-8 ZIP 读取器校验，清单无缺项。
- **Linux AMD64 / ARM64**：两个 tar.gz 均可正常读取，包含对应架构 ELF 二进制和 `CommBox-Manual.md`；架构分别为 x86-64 / AArch64。Go 构建元数据指向提交 `9d6ac76ddf9e`，`vcs.modified=false`；AMD64 在当前检查环境执行 `-version` 返回 `1.1.2`。ARM64 在 x86-64 检查环境仅核对 ELF 架构和构建元数据，未在本机执行 ARM64 二进制。
- **macOS Intel**：DMG 的 UDIF `koly` trailer 正确；原生 macOS Runner 已完成 DMG 验证、只读挂载、App 主程序可执行性、Applications 链接、Info.plist 版本一致性和 `codesign --verify --deep --strict` 检查。
- **macOS Apple Silicon**：Job `146609243694` 已成功；原生 macOS Runner 完成 DMG 验证、只读挂载、App 主程序可执行性、Applications 链接、Info.plist 版本一致性和 `codesign --verify --deep --strict` 检查；Artifact `16057335536` 已生成。
- **签名状态**：macOS 当前为 ad-hoc 签名，尚未进行 Apple 公证。
- **发布清单**：Windows 包内已有各自的 SHA-256 清单；正式 Release 的统一跨平台 `SHA256SUMS.txt` 尚未生成。

上一轮候选提交 `4327ec7` / Run `47805226852` 的五平台产物已被本轮 `9d6ac76` 候选构建取代，不应再作为本次发布候选附件。当前五个已下载 Artifact 仍是 Actions 候选附件，不是正式 GitHub Release。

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

PR #24 已将包含 PR #23 两项 P2 修复的最新 main 同步至 `release/commbox-v1.1.2`，候选源码基线为 `9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`。本轮五个平台候选构建和 Linux Race Detector 已通过；后续 PR #25 仅更新验收文档，不修改产品代码、SQLite Schema、版本号或发布工作流。候选分支 push 不会创建 Tag 或 Release。正式发布仍须完成四种 scope 演练、独立发布审查及全部必需现场验收，并由发布负责人明确授权；最终发布工作流还必须同时满足 `publish=true` 与 `hardware_acceptance_confirmed=true`。


## PR #19 / #20 / #21 / #23 / #24：修复与候选分支同步

- **PR #19**：[#19](https://github.com/xiaolengWangWang/serial-tool/pull/19)，合并提交 `2ac2843206278d9945347d6326fd1a2a5af75c5d`。修复被动断开会话收尾、旧连接回调 epoch 隔离，以及诊断 ZIP 硬链接不可用时的独占复制回退。
- **PR #20**：[#20](https://github.com/xiaolengWangWang/serial-tool/pull/20)，验收文档同步合并提交 `6d25795beb62abbe7340b9cae9104daa1d5f922e`。
- **PR #21**：[#21](https://github.com/xiaolengWangWang/serial-tool/pull/21)，候选分支同步合并提交 `4327ec7d437d941a1c8f6ac4239110e762048602`。
- **PR #23**：[#23](https://github.com/xiaolengWangWang/serial-tool/pull/23)，后续两项 P2 修复合并提交 `d9a12ca4ef2de0cd7df2dacfeab4d9f68a37e402`：Windows UI 将 `StateReconnecting` 视为仍有效、可主动断开的连接会话；SQLite 管理卷仅允许硬链接原子发布，硬链接不可用时 fail closed；`O_EXCL` 复制回退仅保留给已完成的诊断包导出。
- PR #23 新增 Windows 重连状态和 SQLite 管理卷原子发布回归测试；Windows / Ubuntu CI、SQLite Windows / macOS / Linux Race / Throughput 和 Windows 构建检查通过。Codex 独立代码复核完成且无新增发现；PR #19 / #23 的四条 P2 审查线程均已回复并解决。
- **PR #24**：[#24](https://github.com/xiaolengWangWang/serial-tool/pull/24)，将最新 main 同步到 `release/commbox-v1.1.2`，合并提交 `9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`。
- PR #24 合并后 CommBox CI Run `47810780803` 的 Windows / Ubuntu 均通过。候选 Build and release Run `47810780705` 的 Windows x64、macOS Intel、macOS Apple Silicon、Linux AMD64 / ARM64 五个平台构建和 Linux Race Detector 全部通过；macOS Apple Silicon Job `146609243694` 已完成原生 DMG 挂载、版本和签名验证。
- 正式候选分支当前源码基线为 `9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`。五个平台 Artifact 均来自该提交并已生成；本地 SHA-256 与 GitHub Digest 一致，ZIP CRC 全部通过。
- 正式 Tag `v1.1.2` 未创建，GitHub Release 未发布。Windows / macOS 实机 GUI、真实串口 loopback、现场小时级存储压力、人工 Sidecar 恢复演练、四种 workflow_dispatch scope 演练和发布负责人正式验收仍未完成；CI 通过不替代这些验收。


## 2026-12-07 最新候选复验记录（提交 9d6ac76）

本节为最新状态，取代本文较早候选分支、旧 Artifact 和旧 CI Run 的“最新状态”表述。

### PR #23 / PR #24

- PR [#23](https://github.com/xiaolengWangWang/serial-tool/pull/23) 已合并 main，提交 `d9a12ca4ef2de0cd7df2dacfeab4d9f68a37e402`。修复 Windows TCP 自动重连期间 UI 错误清除连接状态的问题，并新增状态回归测试。
- SQLite 管理卷发布仅允许硬链接原子发布；硬链接不可用时 fail closed，不复制到最终 `.sqlite3` 文件名。诊断 ZIP 的 `O_EXCL` 独占复制回退单独隔离；新增管理卷原子发布回归测试。
- PR #23 的 Windows / Ubuntu 完整 CI、SQLite Windows / macOS / Linux Race / Throughput、Windows 构建及独立 Codex 代码审查均通过；审查无新增发现。PR #19 对应的两条 P2 review thread 已回复并解决。
- PR [#24](https://github.com/xiaolengWangWang/serial-tool/pull/24) 已将 main 同步到 `release/commbox-v1.1.2`，合并提交及当前候选源码基线：`9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`。
- PR #24 合并后 CommBox CI Run [`47810780803`](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47810780803) 的 Windows / Ubuntu 均通过。候选 Build and release Run [`47810780705`](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47810780705) 已取得成功终态，五个平台构建及 Linux Race Detector 全部通过；正式 Release Job 按门控条件跳过。

### 最新五平台候选 Artifact

五个 Artifact 均来自 Run `47810780705`，源码提交均为 `9d6ac76ddf9e2d8b0ae6311a646562ecc2129652`。五个外层 ZIP 均已下载；本地计算的 SHA-256 与 GitHub Artifact Digest 完全一致，ZIP CRC 全部通过。

| 平台 | Artifact ID | 大小（bytes） | SHA-256 |
| --- | ---: | ---: | --- |
| Windows x64 | 16056630318 | 23530118 | `781bda5f0f449212a50f400f99165a1ceead37d83a67e707b93b82d6c054eeec` |
| macOS Intel | 16055448757 | 5959677 | `62f1e27ffaa72d9974580d9e97948bcd5b466396fb85bf8735f7246b64601a72` |
| macOS Apple Silicon | 16057335536 | 5503188 | `d71501e53a3dfef3b4f1e000b4e5f48502d57ebe2599ce28897029dd12077d31` |
| Linux AMD64 | 16055676258 | 7940287 | `05ebb486ca074d520f787831d327115012c0a5f4f28aa7d86353816489ed5fac` |
| Linux ARM64 | 16055373639 | 7488931 | `75d13b07569fdfa36acfa4541172e5dd7dd91bb51624c83156b851d73043a46d` |

- Windows 外层 ZIP 可正常解压，内部完整包和 GUI 包均存在。
- Linux AMD64 / ARM64 外层 ZIP 可正常解压，均包含对应架构 tar.gz、独立二进制和手册。
- macOS Intel / Apple Silicon 外层 ZIP 可正常解压，分别包含对应 DMG；两种 DMG 均由原生 macOS Runner 完成镜像验证、只读挂载、App 内容和版本检查及 codesign 检查。
- 本轮已重新核验五个外层 ZIP 的 SHA-256 与 CRC；Windows 完整安装包 7 项、GUI 包 5 项内部 `SHA256SUMS.txt` 均逐文件匹配。Linux AMD64 / ARM64 ELF 架构分别为 x86-64 / AArch64，Go 构建版本为 1.26.0，SQLite 驱动为 `modernc.org/sqlite v1.60.1`，源码 revision 指向 `9d6ac76ddf9e`。AMD64 在当前检查环境执行 `-version` 返回 `1.1.2`；ARM64 未在 x86-64 检查环境执行。两个 macOS DMG 均已由原生 Runner 完成只读挂载、App 内容、版本及 codesign 验证。
- macOS 仍为 ad-hoc 签名，尚未 Apple 公证。候选附件不是正式 GitHub Release；统一跨平台 `SHA256SUMS.txt` 尚未生成。

### 正式发布状态与未完成门槛

- 正式 Tag `v1.1.2`：未创建；GitHub Release：未发布。
- 尚未完成：Windows / macOS 实机 GUI、真实串口 TX/RX loopback、现场小时级存储压力、人工 Sidecar 恢复演练、诊断包现场脱敏检查、四种 workflow_dispatch scope（`windows`、`windows-android`、`desktop`、`all`）实际演练、独立发布审查批准。
- CI 和候选包静态检查不能代替现场验收。正式发布须由发布负责人明确授权，并满足 `publish=true` 与 `hardware_acceptance_confirmed=true` 门控。
