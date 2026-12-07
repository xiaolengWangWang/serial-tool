# CommBox / VirtualCOM SQLite v1.6.0 — 发布验收记录

> 本文包含 SQLite v1.6.0 的历史性能快照，以及 CommBox v1.1.2 当前代码分支的独立验收状态。历史快照不替代当前 Run 和现场证据。

## 当前发布状态（2026-12-07）

- 仓库：`xiaolengWangWang/serial-tool`
- CommBox：`v1.1.2`；VirtualCOM：`v0.2.3`（保持独立版本）
- SQLite：`v1.6.0 / Schema v2`
- 产品代码初始验证提交：`003046d747abb8e87553737935dfa28d40ec2b2b`
- 发布门控修复提交：`d0e62a10d20fa7176d085f4730588377584e69de`
- 诊断报告修复提交：`6ed800ede982423d6a73027c488923cb0f92cbc3`
- PR #15：[#15](https://github.com/xiaolengWangWang/serial-tool/pull/15)，已于 2026-12-07 07:11:55 UTC Squash 合并。
- 产品代码 PR #15 合并提交：`5425709bc4a5667bdbce6bd34e82316af1479a4c`。
- 文档 PR #16 合并提交：`0951f98813cce48edff1f5a8f0e73f4f0524c240`；PR #17 文档更新基线 main HEAD 为该提交，合并后 CommBox CI Run `47778072553` 的 Windows 2025、Ubuntu 24.04 均通过。
- 正式候选分支：`release/commbox-v1.1.2`；最新候选构建提交 `bf000de9ea4a0d6a04724907a9df4994ac833ac3`，以 main 当前基线同步，产品代码未变。
- CommBox CI Push Run `47762630444`：Windows 2025、Ubuntu 24.04 测试与静态检查通过。
- CommBox CI PR Run `47762639068`：Windows 2025、Ubuntu 24.04 测试与静态检查通过。
- SQLite v1.6 implementation PR Run `47762639065`：Windows、macOS、Linux Race Detector、Linux Throughput 均通过。
- Build and release Push Run `47762630461`：Windows x64、macOS Intel / Apple Silicon、Linux AMD64 / ARM64 五平台构建通过；Race Detector 通过。
- Build and release PR Run `47762639062`：Windows AMD64 构建通过；PR 事件下 Race、Android、Release Job 按条件跳过。Race 已由 Push Run 和 SQLite CI 单独验收。
- 五个平台 Actions Artifact ZIP 已下载复核：外层 SHA-256 与 GitHub Artifact digest 一致、ZIP CRC 全部通过；Windows 完整包和 GUI 包内部 SHA-256 全部匹配；Linux 二进制架构、版本与 SQLite 驱动元数据已核对；macOS DMG 由原生 Runner 完成验证、挂载、版本和签名检查。详细 Artifact ID 与摘要见 [CommBox v1.1.2 正式发布验收记录](releases/acceptance-v1.1.2.md)。
- 新增关闭重试、Sidecar 持久化失败保护、Lease 清理重试、v2 摘要篡改拒绝和 v1 兼容警告测试；诊断报告删除未计算的分卷 `checksum_verified` 字段并增加回归断言。提交 `6ed800e` 对应 CommBox / SQLite 自动化工作流全部通过。
- 诊断包对 Sidecar 摘要采用 64 MiB 内存保护上限；超过时记录警告，不影响恢复端 256 MiB 的显式恢复上限。
- 正式候选分支早期 Push Run `47770970956`（CommBox CI）与 `47770970981`（五平台构建 + Race）全部通过。最新候选提交 `d28535b` 的 Push Run `47771764483`（CommBox CI）和 `47771764398`（五平台构建 + Race）也全部通过；五个 Artifact ZIP 的 SHA-256 与 GitHub digest 一致、ZIP CRC 通过，Windows 完整包 7 项和 GUI 包 5 项内部 SHA-256 全匹配，Linux AMD64/ARM64 架构、Go 1.26.0、SQLite v1.60.1 和 revision 元数据正确，macOS DMG trailer 与原生 Runner 检查通过。
- PR #16、PR #17 已合并 main；PR #17 合并后 main CI Run `47779749288` 的 Windows / Ubuntu 均通过。候选分支同步 main 后 CommBox CI Run `47780191735` 和五平台构建 + Race Run `47780191796` 全部通过；最新五个 Artifact ZIP 的 SHA-256 与 GitHub digest 一致、ZIP CRC 全部通过，Windows 7 / 5 项内部 SHA-256 清单匹配，Linux ELF 架构 / Go / SQLite / revision 元数据正确，macOS DMG UDIF 和原生 Runner 检查通过。四种正式发布 scope 的 workflow_dispatch 实际演练仍未完成；Windows/macOS GUI、真实串口、小时级现场存储压力、人工 Sidecar 恢复和独立代码审查仍待完成。
- v1.1.2 Tag：未创建；GitHub Release：未发布（已重新查询 GitHub Tag / Release 接口，均不存在）。当前五平台产物是 Actions 预览附件，不是正式 Release。
- 正式发布工作流要求精确分支名 `release/commbox-v1.1.2`；该分支现用于同步 main 并生成发布候选构建。
- 本次已合并代码，但尚未正式发版：不创建正式 Tag、不发布正式版本。Release 工作流已修复为仅在最终发布门控通过后创建 Tag。

## 历史实施与性能快照

以下章节记录 SQLite v1.6.0 原实施分支此前完成的自动化验证、性能基准与安装包检查。所有历史 Run ID、旧版本号、旧分支及旧 PR 状态仅用于追溯，不应作为 CommBox v1.1.2 当前分支的验收凭证。

## 1. SQLite v1.6.0 自动化验收

| 检查项 | 结果 |
| --- | --- |
| Windows `go test -count=1 -timeout=10m ./...` | 通过 |
| Linux `go test -race -count=1 -timeout=10m ./...` | 通过 |
| Linux `go vet ./...` | 通过 |
| `go mod tidy -diff` | 通过 |
| macOS Race、Go Vet、desktop bridge 和 GUI layout smoke test | 通过 |
| 生产 50 MiB 阈值自动切卷 | 通过 |
| 13 卷 / 12 次连续切卷及跨卷查询 | 通过 |
| 诊断导出期间并发写入 | 通过 |
| 失败批次 sidecar 跨卷恢复 | 通过 |
| 205 条 sidecar 分批恢复 | 通过 |
| 重复恢复幂等、跨 Store 拒绝和内容不一致拒绝 | 通过 |
| UID 并发唯一性和格式检查 | 通过 |

### 自动切卷和跨卷查询

- 默认阈值 50 MiB，后台每 500 ms 检查数据库、WAL、SHM 文件总大小。
- 52 MiB 载荷验证真实生产阈值切卷。
- 13 卷 / 12 次连续切卷测试验证 Volume ID / Previous Volume ID 链、Session UID 连续性、每卷本地计数、gzip 归档清单和跨卷时间顺序查询。
- 自动化多卷压力测试通过；小时级现场持续运行仍需补充。

### 失败批次恢复

`EngineStore.RecoverFailedBatchSidecar` 已实现：
- 新写入 Sidecar 使用 format_version=2，SHA-256 嵌入 JSON 并覆盖除校验字段外的规范 JSON 主体；修改内容会被恢复端和诊断导出检测。
- 旧 format_version=1 Sidecar 仍允许显式恢复，但恢复结果明确返回 `checksum_verified=false` 和未校验警告。

- 校验 sidecar 路径、Store UID、来源 Volume ID 和完整分卷链。
- 暂停新事件进入 Recorder，等待已接受事件排空。
- 在所有分卷中扫描 `event_uid`。
- 对已存在事件逐字段比较会话元数据、事件元数据和原始 BLOB；一致则跳过，不一致则拒绝。
- 只补入全卷链确认缺失的事件，每 100 条一个事务。
- 中途退出后可重新执行；已提交事件会重新识别并跳过。
- 原始 sidecar 保留，不自动删除，不盲目重放 COMMIT 结果不确定的批次。

覆盖测试：活动卷内已提交/缺失事件、跨封存卷与活动卷核对、205 条分批恢复、重复执行幂等、跨 Store 拒绝和内容不一致拒绝。

Windows 数据库管理窗口和 macOS 分析中心已增加“恢复失败批次”入口。GUI 编译通过，真实桌面点击演练仍待完成。

## 2. Recorder 写入性能优化

### 多行 SQL 批量写入

`InsertEventsBatch` 已由逐条事件/载荷 INSERT 改为：

- 一次多行事件 INSERT，并通过 `RETURNING id,event_uid` 获取事件 ID。
- 一次多行原始载荷 INSERT。
- 仍在同一 SQLite 事务中提交。
- 保留唯一约束、外键、统计触发器、FTS、WAL 和回滚语义。

最新 Intel Xeon 6975P Runner 的 SQLite 100 条批量写入吞吐为 37,814～38,188 events/s。

### 事件 UID 优化

`newUnifiedEventUID` 每个进程只生成一次 128 位随机起点，之后使用线程安全的 128 位递增序列：

- 输出仍为 32 位小写十六进制字符串。
- 16 个并发生产者生成 16,384 个 UID，无重复。
- 三次微基准：36.04～36.71 ns/op，32 B/op，1 alloc/op。
- 避免每条事件都调用 `crypto/rand.Read`。

## 3. 最新 Recorder 性能结果

### EPYC 7763 Runner

CI：`47612448520`，Linux AMD64，Go 1.26.0，`-benchtime=10s -count=5`。五次端到端中位数 22,372 events/s。

| 测试 | 五次结果 | 中位数 |
| --- | --- | ---: |
| Recorder 端到端 | 21,936 / 22,397 / 22,372 / 22,349 / 22,377 events/s | 22,372 |
| Recorder 入队 | 2,345,735 / 2,382,196 / 2,328,491 / 2,213,965 / 2,344,616 events/s | 2,344,616 |
| SQLite 100 条批量事务 | 23,592 / 23,623 / 23,603 / 23,703 / 23,666 events/s | 23,623 |

UID 微基准约 50.6～51.6 ns/op，32 B/op，1 alloc/op。20 秒 Profile 的端到端吞吐为 22,406 events/s。

### EPYC 9V74 Runner

CI：`47613063542`。

- Recorder 端到端：24,633 / 24,743 / 24,645 / 24,762 / 24,753 events/s。
- 中位数：24,743 events/s。
- SQLite 100 条批量事务中位数：23,623 events/s。
- UID 微基准中位数：48.15 ns/op。

### Intel Xeon 6975P Runner

最新 CI：`47613602335`。

- Recorder 端到端：37,592 / 36,848 / 33,958 / 37,497 / 37,516 events/s。
- 中位数：37,497 events/s。
- SQLite 100 条批量事务中位数：38,312 events/s。
- UID 微基准：35.86 / 35.96 / 36.92 ns/op，中位数 35.96 ns/op。
- 并发 UID 微基准：1 / 4 / 16 CPU 下约 38.9 / 69.6 / 108.1 ns/op。

**性能结论：** 多行 SQL 和进程序列 UID 优化后，EPYC 7763、EPYC 9V74 与 Intel Xeon 6975P 三种 CPU 型号的五次 CI 样本均超过 10,000 events/s。EPYC 7763 同型号旧基线为 7,418 events/s，新结果为 22,372 events/s，约 3 倍。由于 Runner 不是同一物理实例，该倍数不作为严格同机 A/B 结论。现场硬件仍需复测。

UID 优化后 Profile 的 Linux `Syscall6` 样本占比降至约 4.78%～5.96%，此前约为 25%。并发 UID 生成在 16 CPU 下约 108 ns/op。没有通过降低 SQLite 同步级别、事务原子性或持久性来提高吞吐。

## 4. 五平台构建与安装包验收

此前构建 Run `47611755490` 五个平台均成功；最新构建 Run `47612663905` 也已完成五个平台验收：

| 平台 | 结果 |
| --- | --- |
| Windows x64 | 通过 |
| Linux AMD64 | 通过 |
| Linux ARM64 | 通过 |
| macOS Intel | 通过 |
| macOS Apple Silicon | 通过 |

- Windows 完整 ZIP 与 GUI ZIP 的 CRC 和 SHA256 清单校验已通过。
- Linux AMD64 / ARM64 二进制架构和 tar.gz 内容已检查；AMD64 `--version` 返回 `0.11.10`。
- macOS Intel 与 Apple Silicon DMG 均完成挂载检查，验证 App 主程序、Info.plist 版本、Applications 链接和代码签名。
- Windows/macOS GUI 当前均已编入数据库分析、诊断包导出和失败批次恢复入口。
- 本轮五个 Actions Artifact ZIP 已下载到独立检查环境并全部通过 ZIP CRC 检查：Windows x64 23,448,959 bytes（Artifact 15971976082）、Linux AMD64 7,931,512 bytes（15971468577）、Linux ARM64 7,482,368 bytes（15971603134）、macOS Intel 5,924,176 bytes（15971008407）、macOS Apple Silicon 5,467,110 bytes（15971187870）。
- Windows 内层完整 ZIP 与 GUI ZIP 均通过 CRC 检查；完整 ZIP 的 7 项 SHA-256、GUI ZIP 的 5 项 SHA-256 全部匹配。完整包含 CommBox、CommBox-CLI、VirtualCOM-GUI、VirtualCOM 和文档；GUI 包含 CommBox 主程序及对应文档。
- Linux AMD64 / ARM64 tar.gz 均可正常读取，包含对应架构二进制和手册；二进制分别识别为静态链接 ELF x86-64 / AArch64，均为可执行文件。AMD64 二进制在检查环境执行 `-version` 返回 `0.11.10`；构建脚本也在两个原生 Runner 上执行版本核对。
- macOS Intel / Apple Silicon DMG 均通过 UDIF `koly` trailer 检查；两个原生 Runner 均执行 `hdiutil verify`、只读挂载、App 可执行文件、Applications 符号链接、Info.plist 版本和代码签名检查。
- 上述是当前构建产物的静态完整性和安装镜像结构验收，不代替用户桌面环境实际启动、串口权限和交互操作验收。
- 安装包构建成功不等于用户桌面环境的实机 GUI 验收通过。



### 最新 Run 476126 产物复核

| 平台 | Artifact ZIP 大小 | Artifact ID |
| --- | ---: | ---: |
| Windows x64 | 23,449,360 bytes | 15972216564 |
| Linux AMD64 | 7,931,438 bytes | 15972390625 |
| Linux ARM64 | 7,482,424 bytes | 15971938195 |
| macOS Intel | 5,924,281 bytes | 15971938436 |
| macOS Apple Silicon | 5,466,938 bytes | 15972216677 |

该次最新构建附件已下载并重新检查：

- Windows 完整 ZIP 与 GUI ZIP 均通过 CRC 检查；逐项校验 `SHA256SUMS.txt`，所有文件摘要匹配。
- Linux AMD64 为静态链接 ELF x86-64，执行 `--version` 返回 `0.11.10`；Linux ARM64 为静态链接 ELF AArch64。
- 两个 Linux tar.gz 均包含对应架构二进制和 `CommBox-Manual.md`。
- macOS Intel / Apple Silicon DMG 的 UDIF trailer 均为 `koly`；两个原生 Runner 均完成只读挂载、App 可执行文件、Applications 链接、Info.plist 版本及代码签名检查。

## 5. 诊断包和归档恢复

- ZIP 诊断包包含运行时、分卷链、SQLite integrity / foreign_key 检查、Recorder 状态、失败批次摘要和归档清单。
- 默认不包含原始通信 BLOB、数据库文件、gzip 归档、设备目标地址、密码和 AI 凭据。
- 诊断导出期间只短暂持有 EngineStore 读锁，通信写入可继续进入 WAL；关闭与导出通过 rotationMu 串行化。
- gzip 归档包含 SHA-256 清单；恢复时校验压缩摘要、解压后摘要、大小上限、SQLite integrity、Schema 和 Volume 身份。
- 归档恢复 API 自动化测试通过；归档成功后不会删除原始数据库。

## 6. 剩余正式发布门槛

1. Windows 和 macOS 实际桌面环境启动 GUI，完成数据库多卷分析、诊断 ZIP 导出、失败批次恢复和正常关闭实机冒烟测试。
2. 真实串口设备或硬件 loopback 完成 TX/RX 连续收发、断线重连和事件持久化验证。
3. 生产 50 MiB 阈值下进行小时级持续运行、多会话和更多分卷的现场压力测试。
4. 使用真实失败批次 sidecar 完成人工恢复演练，核对已提交跳过、缺失事件补入、原始文件保留和恢复结果。
5. 在明确的参考硬件上复测 UID 优化后的性能，确认 10,000 events/s 是否为硬性发布门槛。
6. 完成独立代码审查；当前没有独立审查结论。

## 7. 发布控制状态（当前状态以文档顶部为准）

- PR #14 的 CommBox v1.1.2 发布准备变更已合并 main。
- 审核修复分支已补齐 TryLock、断开事件会话关联、关闭重试、Sidecar 大小/摘要校验、诊断路径脱敏、有界文件读取、归档清单限额和设置文件安全写入。
- 当前代码提交 `37f43d4` 的 Windows/Linux 全量测试、Linux Race Detector、五平台构建均已通过。
- 最新五平台产物已下载核验：外层 ZIP CRC 全部通过，Windows 完整包/GUI 包 SHA-256 全部匹配，Linux 二进制架构与版本号正确，macOS DMG 原生 Runner 挂载和签名检查通过。
- Windows/macOS GUI 实机验收、真实串口 loopback、50 MiB 阈值小时级多卷压力和人工失败批次恢复演练仍待完成。
- PR #15 产品代码和 PR #16 验收文档均已合并 main；PR #16 合并提交为 `0951f98`。`release/commbox-v1.1.2` 的最新五平台候选构建源码仍为 `d28535b`，五平台构建和 Race 已通过。
- CommBox v1.1.2 Tag 尚未创建，GitHub Release 尚未发布。
- 在代码修复、集中复核、最新提交统一测试及必需的实机验收全部完成前，不创建正式 Tag、不发布正式版本。



## 8. 历史 Run 476144 自动化与产物验收快照（非 v1.1.2 当前验收）

### 生产阈值连续切卷

新增 `TestEngineStoreRepeatedProduction50MiBRotations`，在默认 50 MiB 阈值下连续写入 3 次 52 MiB 载荷，形成 4 个分卷。核对 Session UID 连续性、Volume ID / Previous Volume ID 链、前三卷 gzip 与 manifest、跨卷汇总查询。Windows 全量测试、Linux Race、macOS Race 均通过。Windows 压力测试的 Recorder 空闲等待由 10 秒扩展至 2 分钟，避免较慢 Runner 误报超时；失败时自动关闭 Store，避免 SQLite 文件句柄残留。

### 最新性能复测

Run 47614483545，Intel Xeon 6975P-C，Linux AMD64，Go 1.26.0：

- Recorder 端到端五次：36,673 / 32,734 / 36,649 / 36,686 / 36,676 events/s；中位数 36,673，平均 35,884，最低 32,734。
- SQLite 100 条批量事务：37,795 / 37,810 / 37,862 / 37,796 / 37,648 events/s；中位数 37,796。
- UID 单线程：36.09～36.98 ns/op；并发 1 / 4 / 16 CPU 中位数约 38.81 / 70.96 / 107.4 ns/op；均为 32 B/op、1 alloc/op。
- CPU Profile：SQLite VDBE 累计约 62.91%，B-tree insert 约 22.55%。分配 Profile 中 `driverArgsConnLocked` 约 41.00%，`InsertEventsBatch` 累计约 96.70%，SQLite bind 约 13.98%。

该轮五次端到端样本均超过 10,000 events/s。结合 EPYC 7763、EPYC 9V74 和 Xeon 6975P 的前序五次基准，CI 参考环境已达到目标；现场硬件仍须复测。

### 最新五平台构建产物（CommBox 1.0.1）

Run 47614483486 已完成五平台构建，产物下载后逐项检查：

| 平台 | Artifact ID | Artifact ZIP 大小 |
|---|---:|---:|
| Windows x64 | 15973305232 | 23,452,242 bytes |
| Linux AMD64 | 15973235054 | 7,931,997 bytes |
| Linux ARM64 | 15973091567 | 7,482,798 bytes |
| macOS Apple Silicon | 15973011416 | 5,467,735 bytes |
| macOS Intel | 15972737235 | 5,924,349 bytes |

- 五个外层 Artifact ZIP 全部通过 CRC 检查。
- Windows 完整 ZIP 与 GUI ZIP 均通过 CRC；完整包 7 项、GUI 包 5 项 SHA-256 全部匹配。
- Linux AMD64 / ARM64 tar.gz 均包含对应架构的静态链接 ELF 和手册；AMD64 在检查环境执行 `-version` 返回 `1.0.1`，ARM64 由原生 Runner 执行版本检查。
- macOS Intel / Apple Silicon DMG 的 UDIF trailer 均为 `koly`；两个原生 Runner 均通过只读挂载、App 可执行文件、Applications 链接、Info.plist 版本和代码签名检查。
- 这些是 Actions 验收附件，不是正式 Release。

### 正式版本号阻断项

当前源码常量为 `1.0.1`，但 Git Tag `v1.0.1` 已存在，GitHub Release 也已于 2026-12-05 发布（Windows x64 维护更新）。不能复用既有 Tag / Release。SQLite v1.6.0 正式发版前，必须确认下一个版本号，并同步更新 `core/modes.go`、Windows versioninfo、macOS Info.plist、新版本发布说明和 CI 校验。既有 `docs/releases/release-v1.0.1.md` 是已发布版本的历史说明，不应改写成 SQLite v1.6.0 发布说明。

### CommBox v1.1.0 发布范围

产品版本定为 CommBox v1.1.0，SQLite 存储改造继续使用 v1.6.0 名称。本版以 Windows、macOS 和 Linux 的桌面 GUI 及 CLI 验收为准。按已批准的验收口径，实物串口、小时级现场压力和独立审查列入发布说明，后续补验。发布前校验与发布提交一致的五平台构建产物，并确认新标签未被使用。
