# CommBox / VirtualCOM SQLite v1.6.0 — 发布验收记录

- 记录日期：2026-12-06
- 仓库：xiaolengWangWang/serial-tool
- 分支：`feature/sqlite-unified-v1.6.0-implementation`
- 已完成自动化验收的代码提交：`c550857a62651abb3d2170a4cc7ab1eccfb67006`（之后提交仅同步验收文档）
- Draft PR：[#7 SQLite v1.6.0 unified event store](https://github.com/xiaolengWangWang/serial-tool/pull/7)
- SQLite CI：[47603775159 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47603775159)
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

本轮新增的 `TestEngineStoreAutoRotatesAtProduction50MiBThreshold` 使用 52 MiB 载荷，验证真实默认阈值下的切卷、旧卷数据完整性、新旧卷链路、跨卷会话 UID、分卷本地计数及归档清单。

本轮还修复了诊断包导出期间持有 `EngineStore.mu` 读锁过久的问题。现在只在复制诊断快照时短暂持锁；诊断导出期间普通通信写入可以继续进入 WAL。新增并发回归测试已在 Linux Race 和 Windows 测试中通过。关闭数据库时也通过 `rotationMu` 与诊断导出串行化，避免导出期间关闭数据库连接。

## 2. Recorder 性能实测

CI 使用 `-benchtime=10s -count=5`，最新五次结果：

| 样本 | 吞吐 |
| --- | ---: |
| 1 | 7,910 events/s |
| 2 | 9,871 events/s |
| 3 | 9,893 events/s |
| 4 | 9,982 events/s |
| 5 | 10,151 events/s |

- 中位数：9,893 events/s
- 平均值：9,561 events/s
- 五次中有四次接近或达到 10,000 events/s，但整体中位数仍低于 10,000。

因此，本轮只确认基准测试稳定可运行，**不将 10,000 events/s 目标标记为通过**。如 10,000 events/s 是硬性发布门槛，需要继续进行性能剖析和优化；不能用单次超过目标的结果代替稳定达标。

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
5. Recorder 性能目标确认：当前五次中位数 9,893 events/s，10,000 events/s 尚未稳定达标。
6. 完成独立代码审查。当前只能记录作者自检，不能冒充独立审查结论。

## 6. 发布状态

- SQLite v1.6.0 自动化 CI：通过。
- 50 MiB 自动切卷与诊断并发写入回归：通过。
- 五平台构建：通过。
- Windows ZIP 内容与 SHA-256：通过。
- 正式 GitHub Release：未创建。
- 正式 Tag：未创建。
- main 合并：未执行。
- PR #7：仍为 Draft，等待剩余发布门槛与审查后再转 Ready。
