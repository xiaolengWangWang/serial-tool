# CommBox / VirtualCOM SQLite v1.6.0 — 发布验收记录

- 记录日期：2026-12-06
- 仓库：xiaolengWangWang/serial-tool
- 分支：`feature/sqlite-unified-v1.6.0-implementation`
- 最新自动化验证代码提交：`5ad7e616ae9de1e8d2cf8be3bb6ded5e085972b8`
- Draft PR：[#7 SQLite v1.6.0 unified event store](https://github.com/xiaolengWangWang/serial-tool/pull/7)
- 最新 SQLite CI 与分层基准：[47605999119 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47605999119)
- 五平台构建：[47603775142 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47603775142)

## 1. SQLite v1.6.0 自动化验收

| 检查项 | 结果 |
| --- | --- |
| Windows `go test ./...` | 通过 |
| Linux `go test -race ./...` | 通过 |
| Linux `go vet ./...` | 通过 |
| `go mod tidy -diff` | 通过 |
| macOS desktop bridge 编译 | 通过 |
| 50 MiB 生产阈值自动切卷回归测试 | 通过 |
| 诊断包导出期间并发写入回归测试 | 通过 |

`TestEngineStoreAutoRotatesAtProduction50MiBThreshold` 使用 52 MiB 载荷，验证真实默认阈值下的切卷、旧卷数据完整性、新旧卷链路、跨卷会话 UID、分卷本地计数及归档清单。

诊断包导出期间不再长时间持有 `EngineStore.mu` 读锁；复制诊断快照时短暂持锁，导出期间普通通信写入可继续进入 WAL。并发回归测试已在 Linux Race 和 Windows 测试中通过。关闭数据库时通过 `rotationMu` 与诊断导出串行化，避免导出期间关闭数据库连接。

## 2. Recorder 分层性能实测

最新 CI：`47605999119`，Linux AMD64 / Go 1.26.0，命令使用 `-benchtime=10s -count=5`。

### Recorder 端到端（入队至持久化）

| 样本 | 吞吐 |
| --- | ---: |
| 1 | 10,091 events/s |
| 2 | 10,648 events/s |
| 3 | 10,679 events/s |
| 4 | 10,732 events/s |
| 5 | 11,585 events/s |

- 中位数：**10,679 events/s**
- 平均值：**10,747 events/s**
- 最低值：**10,091 events/s**
- 五次均超过 10,000 events/s，本次 Linux CI 基准达到 10,000 events/s 验收线。

### 分层诊断数据

| 测试 | 五次结果 | 说明 |
| --- | --- | --- |
| Recorder Enqueue | 3,369,704～3,893,991 events/s | 内存队列、生产者同步与载荷所有权复制 |
| SQLite 100 条批量事务 | 19,853～20,846 events/s | 独立数据库批量写入路径 |
| Recorder Commit Throughput | 10,091～11,585 events/s | 完整入队到持久化路径 |

分层结果显示，内存入队能力和独立 SQLite 批量事务能力均高于 Recorder 端到端吞吐。后续性能分析应重点关注 Recorder 消费、批次组装、提交调度与关闭排空路径；不得通过降低持久性、跳过同步或丢弃事件提高吞吐。

此前 CI 的五次中位数为 9,893 events/s，低于目标。该历史结果保留作为性能改进基线；本节以更新后的 `47605999119` 为最新结果。当前只确认 Linux CI 这一基准环境达标，不推断 Windows/macOS 或现场硬件也具有相同吞吐。

## 3. 五平台构建产物

GitHub Actions 五个平台均成功，以下 SHA-256 为下载后的 Artifact ZIP 摘要，与 GitHub artifact digest 一致。

| Artifact | 大小（bytes） | SHA-256 |
| --- | ---: | --- |
| release-windows-amd64 | 23,408,245 | `8c95206b4ea4d894026e3a6b3a06380c5a2127bfe4a4d666eb68d2dd58dac517` |
| release-linux-amd64 | 7,922,920 | `1d457aa8364711a9b689a3c6c64d0502ac249d632b4485726ea075cf9d906a89` |
| release-linux-arm64 | 7,476,662 | `596dffe90c3dd25e71962948f5206b45ee90d4d20561a9919d69b86a93a5a161` |
| release-darwin-amd64 | 5,904,519 | `651217242ef6cf63301d3fa4902c4a0c7d1da54b181342bf2251542531d7e7b6` |
| release-darwin-arm64 | 5,449,401 | `4c20705817f188ace604d33580ab7c1cf2e28f17260284936736dba2fb84a78e` |

### Windows

- 外层构建 Artifact ZIP 完整性检查通过。
- 完整包 `CommBox-0.11.10-Windows-x64.zip` 和 GUI 包 `CommBox-0.11.10-Windows-x64-GUI.zip` 均已展开检查。
- 两个包的 UTF-8 文件名标志正确；通过 Python ZIP 读取逐项校验 `SHA256SUMS.txt`，所有条目匹配。
- 完整包包含 CommBox、CommBox-CLI、VirtualCOM-GUI、VirtualCOM 和说明文档；GUI 包包含 CommBox 主程序及 GUI 所需文档。
- 当前验收容器的 Info-ZIP 6.00 对中文 ZIP 文件名解码不正确；ZIP 内原始 UTF-8 文件名标志及内容摘要均已用 Python ZIP 解析确认正确。此现象属于当前容器解压工具的 Unicode 兼容限制，不代表 ZIP 字节内容损坏。

### Linux

- AMD64：ELF 64-bit x86-64，静态链接；执行 `--version` 返回 `0.11.10`。
- ARM64：ELF 64-bit AArch64，静态链接。
- 两个 tar.gz 均包含对应架构的可执行文件和 `CommBox-Manual.md`。

### macOS

- Intel 与 Apple Silicon DMG 均已下载并检查。
- 两个 DMG 文件尾部 512 字节 UDIF trailer 的签名均为 `koly`。
- 尚未在交互式 macOS 桌面环境完成挂载、GUI 启动及诊断包导出测试。

## 4. 分卷与统计语义

- 默认切卷触发阈值为 50 MiB，后台每 500 ms 检查数据库、WAL 和 SHM 文件总大小。
- 50 MiB 是触发阈值，不是单个事务或报文的硬上限；单次大载荷可能使当前卷超过阈值后才触发切卷。
- `session_uid` 跨卷保持不变；每卷的 `event_count`、`tx_count`、`rx_count`、字节数和 RTT 统计仅累计本卷事件，不复制上一卷的计数。
- 会话全生命周期统计需要沿分卷链按同一 `session_uid` 汇总。
- 52 MiB 单次载荷自动切卷回归测试已通过；长时间、多卷连续压力测试仍未完成。

## 5. 尚未完成的正式发布门槛

1. Windows 与 macOS 交互式桌面环境：启动 GUI、导出诊断包、关闭程序的实机冒烟测试。
2. 真实串口设备或硬件 loopback 收发测试。
3. 生产 50 MiB 阈值下长时间、多卷连续压力测试，不以单次 52 MiB 切卷测试替代。
4. 失败批次 sidecar 人工核对与恢复流程验证；提交结果不确定时禁止盲目重放。
5. 在 Windows/macOS 与现场目标硬件补充性能基准，验证不同平台的吞吐与持续稳定性。
6. 完成独立代码审查。当前只能记录作者自检，不能冒充独立审查结论。

## 6. 发布状态

- SQLite v1.6.0 自动化 CI：通过。
- Linux Race、Windows 测试、macOS Bridge：通过。
- Linux Recorder 端到端五次基准：全部超过 10,000 events/s。
- 50 MiB 自动切卷与诊断并发写入回归：通过。
- 五平台构建：通过。
- Windows ZIP 内容与 SHA-256：通过。
- Windows/macOS GUI 实机验收：未完成。
- 真实串口 loopback：未完成。
- 长时间多卷压力测试：未完成。
- 失败批次 sidecar 人工恢复验收：未完成。
- 独立代码审查：未完成。
- 正式 GitHub Release：未创建。
- 正式 Tag：未创建。
- main 合并：未执行。
- PR #7：仍为 Draft，等待剩余发布门槛与审查后再转 Ready。
