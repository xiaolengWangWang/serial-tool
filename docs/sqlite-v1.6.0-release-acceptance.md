# CommBox / VirtualCOM SQLite v1.6.0 — 发布验收记录

- 记录日期：2026-12-06
- 仓库：xiaolengWangWang/serial-tool
- 分支：`feature/sqlite-unified-v1.6.0-implementation`
- 产品版本：CommBox 0.11.10 / VirtualCOM 版本随当前安装包
- SQLite 规范：v1.6.0，内部 Schema v2
- PR：[#7 SQLite v1.6.0 unified event store](https://github.com/xiaolengWangWang/serial-tool/pull/7)，仍为 Draft
- 最新完整 SQLite CI：[47611755540 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47611755540)
- 五平台构建及 DMG 挂载检查：[47611755490 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47611755490)
- 最新 CPU/内存剖析：已完成，见下方 Run 47611755540 的 Profile 记录

## 1. SQLite v1.6.0 自动化验收

| 检查项 | 结果 |
| --- | --- |
| Windows `go test -count=1 ./...` | 通过 |
| Linux `go test -race -count=1 ./...` | 通过 |
| Linux `go vet ./...` | 通过 |
| `go mod tidy -diff` | 通过 |
| macOS desktop bridge 编译 | 通过 |
| Engine 生产 50 MiB 阈值自动切卷 | 通过 |
| 13 卷 / 12 次连续切卷及跨卷查询 | 通过 |
| 诊断导出期间并发写入 | 通过 |
| 失败批次 sidecar 恢复 | 通过 |
| 205 条 sidecar 分批恢复 | 通过 |
| Windows/macOS 恢复 UI 编译 | 通过 |

### 自动切卷和跨卷查询

- 默认阈值 50 MiB，后台每 500 ms 检查数据库、WAL、SHM 总大小。
- `TestEngineStoreAutoRotatesAtProduction50MiBThreshold` 使用 52 MiB 载荷验证真实生产阈值。
- `TestEngineStoreLongRunningMultiVolumeQueryContinuity` 实际执行 12 次连续切卷，形成 13 卷；验证 Volume ID / Previous Volume ID 链、Session UID 连续性、每卷本地计数、gzip 归档清单和跨卷时间顺序查询。
- 13 卷自动化压力测试通过；小时级现场持续运行仍需补充。

### 失败批次恢复

新增 `EngineStore.RecoverFailedBatchSidecar`：

- 校验 sidecar 位于当前数据目录，Store UID 和来源 Volume ID 匹配。
- 暂停新事件进入 Recorder，等待已接受事件排空。
- 校验完整分卷链，在所有分卷中扫描 event_uid。
- 已存在事件逐字段比较会话元数据、事件元数据和原始 BLOB；一致则跳过，不一致则拒绝恢复。
- 只补入全卷链中确认缺失的事件，每 100 条一批。
- 中途退出可重新执行；已提交事件会被重新识别并跳过。
- 原始 sidecar 保留，不自动删除，不盲目重放提交结果不确定的批次。

回归覆盖：活动卷内已提交/缺失事件、跨封存卷和活动卷核对、205 条分批恢复、重复执行幂等、跨 Store 拒绝和内容不一致拒绝。

Windows 数据库管理窗口和 macOS 分析中心均已增加“恢复失败批次”入口。当前通过的是编译和自动化测试，桌面实机点击演练尚未完成。

## 2. Recorder 性能实测

基准环境：Go 1.26.0、Linux AMD64、`-benchtime=10s -count=5`。

### 端到端吞吐

| Runner CPU | 五次样本（events/s） | 中位数 | 平均值 |
| --- | --- | ---: | ---: |
| AMD EPYC 9V45 96-Core（Run 47608766825） | 16,383 / 13,782 / 16,098 / 16,320 / 16,239 | 16,239 | 15,764 |
| AMD EPYC 7763 64-Core（Run 47609559220） | 7,476 / 7,418 / 7,403 / 7,451 / 7,415 | 7,418 | 7,433 |

最新 EPYC 7763 Runner 的分层结果：

| 测试 | 五次结果范围 |
| --- | ---: |
| Recorder 入队 | 2,287,392～2,420,204 events/s |
| SQLite 100 条批量事务 | 12,280～12,333 events/s |
| Recorder 端到端 | 7,403～7,476 events/s |

**性能结论：10,000 events/s 尚未达到跨 Runner 稳定验收。** 不同 Runner CPU 型号下吞吐差异明显。较快 Runner 的结果不能代替现场性能，较慢 Runner 的结果也不能单独证明代码回归。当前 CI 已增加 CPU 与内存分配 profile，下一步根据热点决定是否优化批量写入或 Recorder 消费路径。不得降低同步、持久性或数据完整性保障来换吞吐。

### 最新补充基准与 Profile（Run 47611755540）

基准环境：Intel Xeon 6975P-C，Linux AMD64，Go 1.26.0；Recorder 端到端基准 `-benchtime=10s -count=5`。

| 指标 | 五次结果 | 汇总 |
| --- | --- | ---: |
| Recorder 端到端 | 31,710 / 36,736 / 36,650 / 36,848 / 36,888 events/s | 中位数 36,736；平均 35,766 |
| Recorder 入队 | 3,434,368 / 3,457,264 / 3,388,288 / 3,432,915 / 3,268,943 events/s | 3.27M～3.46M |
| SQLite 100 条批量事务 | 37,814 / 37,973 / 38,188 / 37,886 / 37,937 events/s | 37,814～38,188 |
| Event UID 生成 | 36.71 / 36.04 / 36.12 ns/op | 32 B/op，1 alloc/op |

CPU Profile（4 个 Go CPU，20 秒基准）：
- `modernc.org/sqlite/lib._sqlite3VdbeExec` 累计约 62.00% CPU。
- B-tree insert 累计约 20.64%；SQLite parser 累计约 12.99%。
- Mutex Lock / Unlock 自身分别约 5.34% / 4.02%；Linux Syscall6 约 5.27%。

内存分配 Profile（累计约 1.61 GiB alloc_space）：
- `database/sql.driverArgsConnLocked`：约 41.15%。
- `UnifiedDB.InsertEventsBatch`：累计约 96.93%（其中函数自身约 31.85%）。
- `modernc.org/sqlite.(*conn).bind`：约 14.91%。

结论：UID 生成和入队不是当前端到端主要瓶颈；主要开销集中在 SQLite VDBE/B-tree 执行、批量参数转换/绑定及锁同步。该 Xeon Runner 本轮五次均超过 10,000 events/s，但 EPYC 7763 历史基线中位数约 7,418 events/s，因此不能据此宣称跨硬件稳定达标。下一步应在固定参考硬件上比较候选实现，并保持 WAL、事务提交和失败批次保护语义不变。不得仅凭 Profile 百分比就直接改写生产写入路径。

## 3. 五平台构建产物检查

最新一轮五平台构建 Run [47611755490](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47611755490) 已全部成功，Windows x64、Linux AMD64/ARM64、macOS Intel/Apple Silicon 均生成构建产物。该轮 macOS Apple Silicon DMG 的创建、`hdiutil verify`、只读挂载、App 可执行文件、Applications 链接、Info.plist 版本和代码签名检查均通过。以下手工下载检查记录仍对应 Run 47609559198，不将旧轮次的手工检查冒充为本轮下载复核。

构建 Run `47609559198` 的五个平台均成功：

| 平台 | GitHub Artifact ZIP 大小 |
| --- | ---: |
| Windows x64 | 23,437,024 bytes |
| Linux AMD64 | 7,925,355 bytes |
| Linux ARM64 | 7,478,030 bytes |
| macOS Intel | 5,921,148 bytes |
| macOS Apple Silicon | 5,465,527 bytes |

已下载并检查该次构建产物：

### Windows

- 完整包：`CommBox-0.11.10-Windows-x64.zip`。
- GUI 包：`CommBox-0.11.10-Windows-x64-GUI.zip`。
- 两个 ZIP 均通过 CRC / `testzip` 检查。
- 两个包的 `SHA256SUMS.txt` 逐项校验全部匹配。
- 完整包包含 CommBox、CommBox-CLI、VirtualCOM-GUI、VirtualCOM 和说明文档；GUI 包包含主程序及 GUI 文档。

### Linux

- AMD64：ELF 64-bit x86-64，静态链接；执行 `--version` 返回 `0.11.10`。
- ARM64：ELF 64-bit AArch64，静态链接。
- 两个 tar.gz 均包含对应架构的二进制和 `CommBox-Manual.md`。

### macOS

- Intel DMG：5,945,106 bytes。
- Apple Silicon DMG：5,495,099 bytes。
- 两个 DMG 的 UDIF trailer 签名均为 `koly`，构建脚本执行 `hdiutil verify`。
- `hdiutil create - Resource busy` 已通过最多 5 次重试、临时 DMG、校验后原子发布修复。
- 最新构建 Run 47611755490 已在 macOS Apple Silicon Runner 完成 DMG 创建、`hdiutil verify`、只读挂载、App 可执行文件、Applications 链接、Info.plist 版本和代码签名检查。该项 CI 验收通过；用户实际 macOS 桌面环境的启动与交互式冒烟测试仍未完成。
- 尚未在用户实际 macOS 桌面环境完成启动与交互式冒烟测试。

## 4. 诊断包和归档恢复

- ZIP 诊断包包含运行时、分卷链、SQLite integrity / foreign_key 检查、Recorder 状态、失败批次摘要和归档清单。
- 默认不包含原始通信 BLOB、数据库文件、gzip 归档、设备目标地址、密码和 AI 凭据。
- 诊断导出期间只短暂持有 EngineStore 读锁，普通写入可继续进入 WAL；关闭与导出通过 rotationMu 串行化。
- gzip 归档包含 SHA-256 清单；恢复时校验压缩文件摘要、解压后源摘要、大小上限、SQLite integrity、Schema 和 Volume 身份。
- 归档恢复 API 自动化测试通过；原始数据库不会在归档成功后删除。

## 5. 剩余正式发布门槛

1. Windows 和 macOS 实机启动 GUI，执行数据库多卷分析、诊断包导出、失败批次恢复和正常关闭。
2. 真实串口设备或硬件 loopback 完成 TX/RX 连续收发、断线重连和事件持久化测试。
3. 生产 50 MiB 阈值下进行小时级持续运行、多会话和更多卷的现场压力测试。
4. 使用真实失败批次 sidecar 完成人工恢复演练，核对已提交跳过、缺失事件补入、原始文件保留和结果反馈。
5. 已完成 Recorder CPU/内存 profile；仍需定义 10,000 events/s 是否为硬性发布门槛及参考硬件。EPYC 7763 CI 结果约 7,418 events/s，Xeon 6975P CI 结果约 36,736 events/s 中位数，说明必须固定参考硬件后再判定是否达标。
6. 完成独立代码审查；当前没有独立审查结论。

## 6. 发布控制状态

- SQLite v1.6.0 自动化 CI：通过。
- 五平台构建：Run 47611755490 通过。
- macOS Apple Silicon DMG 创建、验证、挂载及 App 元数据检查：通过。
- 五平台基础产物完整性检查：Run 47609559198 已手工下载检查；Run 47611755490 已构建成功，尚未再次逐个手工下载复核。
- 50 MiB 自动切卷与 13 卷连续查询：通过。
- 失败批次跨卷核对与幂等恢复：通过。
- Windows/macOS GUI 恢复入口：代码已接入，实机验收待做。
- Recorder 10,000 events/s 跨环境稳定性：未通过 / 待定义参考硬件。
- 独立代码审查：未完成。
- 正式 GitHub Release：未创建。
- 正式 Tag：未创建。
- main 合并：未执行。
- PR #7：保持 Draft。

以上构建产物为 GitHub Actions 验收附件，不是正式 Release。所有剩余门槛完成前，不合并 main、不创建正式 Tag、不发布正式版本。
