# CommBox / VirtualCOM v1.6.0 — 桌面构建与性能验收记录

- 日期：2026-12-06
- 仓库：xiaolengWangWang/serial-tool
- 分支：feature/sqlite-unified-v1.6.0-implementation
- 验收提交：867df100ef829eff0ad353f8c29185e7ed5ecf89
- SQLite CI：https://github.com/xiaolengWangWang/serial-tool/actions/runs/47598309790 — success
- 桌面包构建：https://github.com/xiaolengWangWang/serial-tool/actions/runs/47598309813 — success

## 1. CI 结果

| 平台/任务 | 结果 |
| --- | --- |
| Windows x64 Go tests | 通过 |
| Linux Race detector | 通过 |
| Linux Go vet | 通过 |
| macOS desktop bridge build | 通过 |
| Linux Recorder throughput benchmark | 16,158 events/s |
| Windows x64 package | 通过 |
| Linux AMD64 package | 通过 |
| Linux ARM64 package | 通过 |
| macOS Intel DMG | 通过 |
| macOS Apple Silicon DMG | 通过 |
| Android | 本轮 push workflow 按条件跳过 |

## 2. Recorder 性能基准

- 测试命令：go test -run '^$' -bench '^BenchmarkUnifiedRecorderCommitThroughput$' -benchtime=5s -count=1 ./core
- 运行环境：Go 1.26.0、Linux AMD64、Intel Xeon 6975P-C。
- 负载：6-byte payload；使用生产默认 4096 队列、100 条批量、150ms 刷新。
- 提交事件：108,519 条。
- 实测吞吐：16,158 events/s。
- 单事件耗时：61,888 ns/op；分配：1,931 B/op、43 allocs/op。
- 优化前同 Runner 基线：8,359 events/s；批次预编译语句复用后提升至 16,158 events/s，约 1.93 倍。
- 此项是 Recorder 存储内核基准，不等同于真实串口硬件的端到端吞吐验收。

## 3. Artifact 校验

以下 SHA-256 是 GitHub Actions Artifact ZIP 的摘要，并已从下载文件重新计算核对。

| Artifact | 大小（bytes） | SHA-256 |
| --- | ---: | --- |
| release-windows-amd64 | 23,405,934 | 24b77b42ef90cf6b01c5b66944efb085e57379f7296123793be904ad328dc7a5 |
| release-linux-amd64 | 7,922,659 | 9e041bf14328c42521a342cb03e308f266eb6c361fd82e2322b978809adfc369 |
| release-linux-arm64 | 7,475,934 | e66538a39b388ee174bf6173bd71113a27f9535a25281b66af0a9b7200727c57 |
| release-darwin-amd64 | 5,903,527 | f15b3073dd49aa2ff4f741754061ab6eeff823077eb77ec5f774e79a75492009 |
| release-darwin-arm64 | 5,448,870 | 89317f0287410cd1da8d18dddfe155896538d2c3a083e23e78e34d54893a120d |

### Windows ZIP 内容

- CommBox-0.11.10-Windows-x64.zip：包含 CommBox、CommBox-CLI、VirtualCOM-GUI、VirtualCOM、说明文档和 SHA256SUMS。
- CommBox-0.11.10-Windows-x64-GUI.zip：仅包含 CommBox 主程序、说明文档、GUI 包说明和 SHA256SUMS。
- 两个 ZIP 的 CRC 检查通过，清单中每个文件的 SHA-256 均匹配。

完整 ZIP：15,572,538 bytes，SHA-256 5b9316b96c8e7b240cc0a6a57c3f97679198f7488010a2a088f5bbf091724d11

GUI ZIP：7,891,822 bytes，SHA-256 dd0826053e2007acc16c44b917ab4a07a2f7d6445c9ef6594ba86546a2d03e12

### Linux / macOS 内容

- Linux AMD64、ARM64 外层 ZIP CRC 通过；内含对应架构的 ELF 可执行文件、tar.gz 和手册。
- Linux tar.gz 均包含可执行文件与手册；AMD64 二进制执行 --version 返回 0.11.10。
- macOS Intel 与 Apple Silicon DMG 外层 ZIP CRC 通过，DMG 均包含 UDIF koly trailer 标记。

## 4. 7z 回退行为

Windows Runner 的系统 bsdtar 3.8.9 在生成完整 7z 和 GUI 7z 时异常退出，退出码为 -1073741819。

回退行为已验证：

1. 完整 ZIP 与 GUI ZIP 先生成并完成 CRC/SHA256 校验。
2. 完整 7z 或 GUI 7z 失败仅输出 Warning。
3. 删除失败的 7z 临时产物，不把损坏附件上传。
4. 重置已处理的可选原生命令退出状态。
5. Windows job 继续上传两个 ZIP，最终构建成功。

因此，7z 现在是可选格式；ZIP 是正式必需交付格式。

## 5. 尚未完成的正式发布验收

- Windows GUI 与 macOS GUI 的实际启动、导出诊断包和关闭冒烟测试。
- 真实串口设备收发验收；CI 中的可选 VirtualCOM provider live test 尚未作为本轮必跑门槛。
- 失败批次 sidecar 的启动后恢复策略；当前仅确保失败批次可持久保留并被诊断包汇总，不自动盲目重放。
- AI .ai.json 诊断查询是独立需求，不属于当前 ZIP 支持诊断包验收。
- 50 MB 生产阈值下的长时间切卷与多卷压力测试。

## 6. 发布状态

- 五平台桌面包构建与校验：通过。
- Recorder 10,000 events/s 目标：通过（实测 16,158 events/s）。
- 正式 GitHub Release：未创建。
- 正式 Tag：未创建。
- main 合并：未执行。
- 当前 Artifact 仅用于验收，不视为正式发行版。
