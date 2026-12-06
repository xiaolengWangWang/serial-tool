# CommBox / VirtualCOM SQLite v1.6.0 — 发布验收记录

- 记录日期：2026-12-06
- 仓库：xiaolengWangWang/serial-tool
- 分支：`feature/sqlite-unified-v1.6.0-implementation`
- 产品版本：CommBox 0.11.10 / VirtualCOM 当前安装包版本
- SQLite 规范：v1.6.0，内部 Schema v2
- 最新产品代码提交：`b411a527aff57496032a25b03343d84b1127fd5b`
- 最新 SQLite CI：[47611755540 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47611755540)
- 最新五平台构建：[47611755490 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47611755490)
- PR：[#7 SQLite v1.6.0 unified event store](https://github.com/xiaolengWangWang/serial-tool/pull/7)，仍为 Draft

## 1. SQLite v1.6.0 自动化验收

| 检查项 | 结果 |
| --- | --- |
| Windows `go test -count=1 -timeout=10m ./...` | 通过 |
| Linux `go test -race -count=1 -timeout=10m ./...` | 通过 |
| Linux `go vet ./...` | 通过 |
| `go mod tidy -diff` | 通过 |
| macOS desktop bridge 编译 | 通过 |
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

最新 CI：Intel Xeon 6975P-C，Linux AMD64，Go 1.26.0，`-benchtime=10s -count=5`。

| 测试 | 五次结果 | 中位数 |
| --- | --- | ---: |
| Recorder 端到端 | 31,710 / 36,736 / 36,650 / 36,848 / 36,888 events/s | 36,736 |
| Recorder 入队 | 3,434,368 / 3,457,264 / 3,388,288 / 3,432,915 / 3,268,943 events/s | 3,432,915 |
| SQLite 100 条批量事务 | 37,814 / 37,973 / 38,188 / 37,886 / 37,937 events/s | 37,937 |

20 秒 CPU Profile 的 Recorder 端到端吞吐为 37,004 events/s。

### 不同 Runner 的历史差异

| Runner CPU / 优化阶段 | Recorder 五次样本（events/s） | 中位数 |
| --- | --- | ---: |
| EPYC 7763，逐条 SQL、每事件随机 UID | 7,476 / 7,418 / 7,403 / 7,451 / 7,415 | 7,418 |
| EPYC 9V74，多行 SQL、每事件随机 UID | 7,094 / 7,292 / 8,816 / 9,993 / 8,401 | 8,401 |
| EPYC 9V45，多行 SQL、每事件随机 UID | 12,032 / 14,736 / 14,741 / 15,180 / 15,936 | 14,741 |
| Intel Xeon 6975P，多行 SQL、进程序列 UID | 31,710 / 36,736 / 36,650 / 36,848 / 36,888 | 36,736 |

UID 优化后 Profile 的 `Syscall6` CPU 样本占比降至 5.27%，此前约为 25%。

**性能结论：** 最新 Intel Runner 五次均超过 10,000 events/s；尚未取得 UID 优化后同一 AMD Runner 型号的复测结果，因此不宣称该指标已跨硬件稳定达标。后续需要定义参考硬件和现场基准。不得降低 SQLite 同步级别、事务原子性或持久性来换取吞吐。

## 4. 五平台构建与安装包验收

最新构建 Run `47611755490` 五个平台均成功：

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

## 7. 发布控制状态

- SQLite v1.6.0 Linux Race / Windows 测试 / macOS Bridge：通过。
- 五平台构建：通过。
- macOS Intel / Apple Silicon DMG 挂载验收：通过。
- 50 MiB 自动切卷与 13 卷连续查询：通过。
- 失败批次跨卷核对与幂等恢复：通过。
- 多行 SQL 批量写入：通过。
- UID 并发唯一性与性能优化：通过。
- 最新 Intel Runner 的 10,000 events/s 基准：通过；跨 Runner 稳定性：待验证。
- Windows/macOS GUI 实机验收：待完成。
- 真实串口 loopback：待完成。
- 小时级多卷现场压力：待完成。
- 独立代码审查：待完成。
- 正式 GitHub Release：未创建。
- 正式 Tag：未创建。
- main 合并：未执行。
- PR #7：保持 Draft。

所有剩余准入项完成前，不合并 main、不创建正式 Tag、不发布正式版本。
