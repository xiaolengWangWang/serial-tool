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
- PR #19 P2 代码修复合并提交：`2ac2843206278d9945347d6326fd1a2a5af75c5d`（被动断开会话收尾、旧连接回调 epoch 隔离、诊断 ZIP 硬链接回退）
- PR #20 验收文档同步合并提交：`6d25795beb62abbe7340b9cae9104daa1d5f922e`
- PR #21 将最新 main 同步至正式候选分支，合并提交：`4327ec7d437d941a1c8f6ac4239110e762048602`
- 正式候选分支：`release/commbox-v1.1.2`，最新五平台候选构建源码提交 `4327ec7d437d941a1c8f6ac4239110e762048602`
- PR #15 原有两条 P2 review thread 已在 PR #19 中回复并解决；仍需独立发布审查批准及现场验收证据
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

合并后复核：PR #15 产品代码、PR #19 两项 P2 修复、PR #16 / #17 / #20 验收文档均已合并 main；PR #20 合并后 main CI Run `47805149272` 的 Windows / Ubuntu 均通过。PR #21 将 main 同步至 `release/commbox-v1.1.2`，候选分支合并提交为 `4327ec7d437d941a1c8f6ac4239110e762048602`；候选分支 CommBox CI Run `47805226823` 和五平台构建 + Race Run `47805226852` 全部成功。PR #15 原有两条 P2 review thread 已在 PR #19 回复并解决；仍需独立发布审查批准及现场验收。正式 Tag `v1.1.2` 和 GitHub Release 均不存在。

## 五平台 Actions 构建产物

来源：Build and release Push Run [`47805226852`](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47805226852)，源码提交 `4327ec7d437d941a1c8f6ac4239110e762048602`。该 Run 的 Windows x64、macOS Intel、macOS Apple Silicon、Linux AMD64、Linux ARM64 五个平台构建及 Linux Race Detector 全部成功；正式 Release Job 按 push 事件及发布门控条件跳过。本轮产物为 Actions 候选附件，不是正式 GitHub Release。

五个外层 Artifact ZIP 均已下载并逐一检查：本地 SHA-256 与 GitHub Artifact Digest 一致，ZIP CRC 全部通过。

| 平台 | Artifact ID | 大小（bytes） | Artifact ZIP SHA-256 |
| --- | ---: | ---: | --- |
| Windows x64 | 16053462219 | 23548737 | `c2b09012cc4380fe42eade5e9e1b6d40c71a975427082ab120e5a34cf1bbefc5` |
| macOS Intel | 16052792039 | 5959254 | `dd276a83bbec7e0a62d6580742ec944b54ba95c3fbd127bf052593f4b8030c94` |
| macOS Apple Silicon | 16052714528 | 5503016 | `20f01c43e9e43e867802c585b990b63cf33b646a32d405c10a014db7215691bd` |
| Linux ARM64 | 16052222867 | 7533420 | `b7c2ba8f1530ea4b92587e370fe1abde89d317dae03e623d8428c2132b75c9cf` |
| Linux AMD64 | 16051499758 | 7991528 | `b4786e8bc3198694d113afc996d19814d5d85c12479825536a41630271fb382c` |

产物内容复核：

- **Windows x64**：完整包和 GUI 包内层 ZIP CRC 均通过；完整包 7 项、GUI 包 5 项 `SHA256SUMS.txt` 全部匹配。CommBox GUI / CLI 和 VirtualCOM GUI / CLI 均为 PE x64；CommBox 使用 Go 1.26.0 与 SQLite `modernc.org/sqlite v1.60.1`，VirtualCOM 保持独立模块版本 `v0.0.0-20261002012444-609217e3e6aa`。
- **Linux AMD64 / ARM64**：两个 tar.gz 均可正常读取，包含对应架构二进制和 `CommBox-Manual.md`；ELF 分别为 x86-64 / AArch64，静态链接。Go 构建元数据均为 Go 1.26.0、SQLite `modernc.org/sqlite v1.60.1`，VCS revision 与 `4327ec7d437d` 一致且 `vcs.modified=false`。AMD64 在当前检查环境执行 `-version` 返回 `1.1.2`；ARM64 在 x86-64 检查环境仅核对架构和构建元数据，未在本机执行 ARM64 二进制。tar.gz 内二进制与外层单文件二进制 SHA-256 一致。
- **macOS Intel / Apple Silicon**：两个 DMG 的 UDIF `koly` trailer 正确。原生 macOS Runner 均执行镜像验证、只读挂载、App 主程序可执行性、Applications 链接、Info.plist 版本一致性和 `codesign --verify --deep --strict`，全部通过。
- **签名状态**：macOS 当前为 ad-hoc 签名，尚未进行 Apple 公证。
- **发布清单**：Windows 包内已有各自的 SHA-256 清单；正式 Release 的统一跨平台 `SHA256SUMS.txt` 尚未生成。

上一轮候选提交 `bf000de` / Run `47780191796` 的五平台产物已被本轮 `4327ec7` 构建取代，不应再作为本次发布候选附件。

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


## PR #19 / #20 / #21：修复、验收文档与候选分支同步

- **PR #19**：[#19](https://github.com/xiaolengWangWang/serial-tool/pull/19)，已 Squash 合并 main，提交 `2ac2843206278d9945347d6326fd1a2a5af75c5d`。修复被动断开后按原 Session UID 结束会话、以连接 epoch 隔离旧回调，以及诊断 ZIP 不支持硬链接时使用 `O_EXCL` 独占复制回退。
- PR #19 回归测试覆盖已断开状态结束会话、被动断开、旧回调与新会话隔离、不支持硬链接回退和目标文件不覆盖；CommBox CI、SQLite v1.6.0 全平台 / Race / Throughput 及五平台预览构建检查均通过。
- PR #15 原有两条 P2 review thread 已回复并解决；独立发布审查批准仍未取得。
- **PR #20**：[#20](https://github.com/xiaolengWangWang/serial-tool/pull/20)，验收文档同步已合并 main，提交 `6d25795beb62abbe7340b9cae9104daa1d5f922e`。
- **PR #21**：[#21](https://github.com/xiaolengWangWang/serial-tool/pull/21)，将最新 main 同步到 `release/commbox-v1.1.2`，合并提交 `4327ec7d437d941a1c8f6ac4239110e762048602`。同步包含 PR #19 的 P2 代码修复及最新验收文档。
- PR #21 合并后 CommBox CI Run `47805226823`（Windows / Ubuntu）和五平台 Build + Linux Race Run `47805226852` 全部成功；五个平台 Artifact ZIP 已完成 SHA-256、CRC、内部清单和版本元数据复核。
- 正式候选分支当前源码基线为 `4327ec7d437d941a1c8f6ac4239110e762048602`。本次五平台产物与该提交一致，旧 `bf000de` 产物不再作为最新候选。
- 正式 Tag `v1.1.2` 未创建，GitHub Release 未发布。Windows / macOS 实机 GUI、真实串口 loopback、现场小时级存储压力、人工 Sidecar 恢复演练、四种 workflow_dispatch scope 演练和独立发布审查仍未完成；CI 通过不替代这些验收。
