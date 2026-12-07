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
- PR #18 文档更新基线 main HEAD：`f9474f507351dab67b18f23df61c5d65ab9ce8b4`
- 正式候选分支：`release/commbox-v1.1.2`，最新候选构建提交 `bf000de9ea4a0d6a04724907a9df4994ac833ac3`（从 main 同步；仅验收文档有差异）
- PR #15 合并前未收到独立 Review submission 或 inline review thread；独立代码审查仍列为正式发布前待办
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

合并后复核：产品代码 PR #15、验收文档 PR #16 和状态更新 PR #17 均已合并 main；PR #17 合并提交为 `f9474f507351dab67b18f23df61c5d65ab9ce8b4`。PR #17 合并后 main CI Run `47779749288` 的 Windows / Ubuntu 均通过。候选分支同步 main 后 CommBox CI Run `47780191735`、五平台构建及 Race Run `47780191796` 全部通过。`v1.1.2` Tag 和 GitHub Release 仍不存在。PR #15 合并前没有独立 Review submission / inline review thread；正式独立代码审查仍需在发布前补齐。

## 五平台 Actions 构建产物

来源：Build and release Push Run `47780191796`，源码提交 `bf000de9ea4a0d6a04724907a9df4994ac833ac3`。这是候选分支同步 main 后的最新五平台预览构建，不是 GitHub Release。五个平台 Artifact ZIP 均已下载；外层 SHA-256 与 GitHub Artifact digest 一致，ZIP CRC 全部通过。

| 平台 | Artifact ID | 大小（bytes） | Artifact ZIP SHA-256 |
| --- | ---: | ---: | --- |
| Windows x64 | 16041643383 | 23524762 | `f519192db0719f1f7f0bf0d2986fdb426d0a1108379053c9960834902922ece9` |
| macOS Intel | 16043050426 | 5957403 | `81b3b2811ad32d7681da8d33daaff6b9a9c73e9f7869e74cc5c1fb184136332d` |
| macOS Apple Silicon | 16041743071 | 5501141 | `71f0658a33ddc91431ab4ef37c001e5c92eb9c358a546376330ff1d748f91861` |
| Linux AMD64 | 16042064041 | 7939227 | `603a89197e9789f3063f0989cf83b7e4e25184ecd15e0fa9aadce7315f4e3cc4` |
| Linux ARM64 | 16042775754 | 7489365 | `a036e325848b0fe4498b4db525fd8eba0a75c5a154286f35f782e0565f6c57d7` |

产物内容检查：
- Windows 完整 ZIP 与 GUI ZIP 均通过 CRC；完整包 7 项、GUI 包 5 项 SHA-256 清单均逐文件匹配。CommBox GUI / CLI 为 PE x64（machine `0x8664`），Go 1.26.0、SQLite `modernc.org/sqlite v1.60.1`，VCS revision 与 `bf000de` 一致且 `vcs.modified=false`；VirtualCOM GUI / CLI 继续使用固定模块版本 `v0.0.0-20261002012444-609217e3e6aa`。
- Linux AMD64 / ARM64 tar.gz 均包含对应架构 ELF 与 `CommBox-Manual.md`；ELF 分别为 x86-64 / AArch64，Go 1.26.0、SQLite `modernc.org/sqlite v1.60.1`，VCS revision 与 `bf000de` 一致且 `vcs.modified=false`。Linux AMD64 实际执行 `-version` 返回 `1.1.2`；ARM64 在当前 x86-64 检查环境仅核对 ELF 架构和构建元数据，未执行 ARM64 二进制。
- macOS Intel / Apple Silicon DMG 均具有合法 UDIF `koly` trailer；原生 macOS Runner 已执行 DMG 验证、只读挂载、App 可执行文件、Applications 链接、Info.plist 版本和 codesign 校验。
- macOS 当前使用 ad-hoc 签名，未进行 Apple 公证。
- 本轮只生成 Actions 预览产物；正式 Release 的统一 `SHA256SUMS.txt` 发布清单尚未生成，不能视为正式发布附件。
- Run `47780191796` 的 `race` 和五个平台 build 全部成功；Android Job 因 Push 事件未触发，Release Job 按发布门控条件跳过。Windows 完整包 7 项和 GUI 包 5 项内部 SHA-256 清单逐文件匹配；Linux AMD64 / ARM64 架构、Go 1.26.0、SQLite v1.60.1 与 `bf000de` revision 元数据正确，Linux AMD64 `-version` 返回 `1.1.2`；两款 macOS DMG 均通过 UDIF `koly` 和原生 Runner 挂载 / 签名检查。Run `47771770891` 的 SQLite Windows / macOS / Linux Race / Linux Throughput 全部成功；PR Build Run `47771770916` 的 Windows x64 预览构建成功，Race / Android / Release 按 PR 事件条件跳过。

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

PR #15 已合并 main。正式候选分支 `release/commbox-v1.1.2` 已基于合并后的产品代码同步并完成五平台候选构建；后续仅同步验收文档，不修改产品代码。该分支 push 只触发构建与 Race 验证，不会创建 Tag 或 Release。正式发布仍须完成四种 scope 演练、独立代码审查及全部必需现场验收，并由发布负责人明确授权；最终发布工作流还必须同时满足 `publish=true` 与 `hardware_acceptance_confirmed=true`。文档同步 PR #16 已合并 main（提交 `0951f98`）；后续 PR #17 已更新 main 验收状态（提交 `f9474f5`）。本轮候选分支同步提交 `bf000de` 只更新验收文档，不修改产品代码、SQLite Schema、发布工作流或 Tag。


## PR #19：两项 P2 审查问题修复（2026-12-07）

- PR：[#19](https://github.com/xiaolengWangWang/serial-tool/pull/19)，已 Squash 合并 main。
- 合并提交：`2ac2843206278d9945347d6326fd1a2a5af75c5d`。
- P2-01 会话生命周期：被动断开按 epoch 记录事件并结束原 Session UID；Windows/macOS 延迟回调验证 epoch，避免误断新会话。
- P2-02 诊断包导出：硬链接不可用时使用 `O_EXCL` 独占复制回退，不覆盖已有文件，并清理失败的部分文件。
- 回归测试覆盖：已断开状态结束会话、被动断开、旧回调与新会话隔离、不支持硬链接回退、目标文件不覆盖。
- PR 检查：CommBox CI Run `47801636321`、Build and release PR Run `47801636360`、SQLite v1.6.0 CI Run `47801639570` 均成功；SQLite Windows、macOS、Linux Race、Go Vet、GUI 桥接、GUI 冒烟和吞吐检查通过。
- PR #15 原有两条 P2 review thread 已回复并解决。
- 合并后 main 提交：`2ac2843206278d9945347d6326fd1a2a5af75c5d`。正式候选分支 `release/commbox-v1.1.2` 仍基于旧候选提交 `bf000de9ea4a0d6a04724907a9df4994ac833ac3`，与当前 main 分支存在分叉（候选分支领先 6 个提交、落后 2 个提交）；旧五平台候选产物不能代替本轮修复后的重新构建。下一步须将 main 同步到候选分支并重新完成五平台构建与 Race Detector。
- 正式 Tag `v1.1.2` 未创建，GitHub Release 未发布。Windows/macOS 实机 GUI、真实串口 loopback、现场小时级存储压力和人工恢复演练仍以本文件后续勾选项为准；CI 成功不替代现场验收。
