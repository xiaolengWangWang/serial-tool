# CommBox / VirtualCOM SQLite v1.6.0 — 最新发布验收记录

- 记录日期：2026-12-06
- 仓库：xiaolengWangWang/serial-tool
- 分支：feature/sqlite-unified-v1.6.0-implementation
- 本轮应用代码构建提交：`65394e0673ff228fc18fc70740e89c7d076ef745`
- Draft PR：[#7 SQLite v1.6.0 unified event store](https://github.com/xiaolengWangWang/serial-tool/pull/7)
- SQLite CI：[47600643709 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47600643709)
- 五平台构建：[47600643682 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47600643682)

## 1. CI 验收

| 检查项 | 结果 |
| --- | --- |
| Windows Go tests | 通过 |
| Linux Race detector | 通过 |
| Linux Go vet | 通过 |
| Go module graph / `go mod tidy -diff` | 通过 |
| macOS desktop bridge build | 通过 |
| Recorder throughput benchmark | 运行通过，性能目标待确认 |

## 2. 五平台构建产物

以下 SHA-256 为 GitHub Actions Artifact ZIP 的摘要，已下载并重新计算，与 GitHub artifact digest 一致。

| Artifact | 大小（bytes） | SHA-256 |
| --- | ---: | --- |
| release-windows-amd64 | 23,406,272 | `a3af29f549a0262c786d10103c50d83f1081b304ca1ab7786f3803fe95688847` |
| release-linux-amd64 | 7,922,636 | `edd303e5336cb89bcf084377b51ff6b77b11af79aa5dbe21a8ba4a8f5d39952f` |
| release-linux-arm64 | 7,475,592 | `6be01ca3bab62ad20fbe517ff36a57c8e47f969e2f5fcc4234dfe53170fb90c0` |
| release-darwin-amd64 | 5,903,554 | `f9fe056ae12398e6f0a15986c92bd2466e078dcb69172cdf7062b790684d17e4` |
| release-darwin-arm64 | 5,448,784 | `39b30fb15765c13564477b0a34cbc523a91a6dab3c37bbd841415c21e2256d55` |

### Windows ZIP

- 完整包 `CommBox-0.11.10-Windows-x64.zip`：15,572,535 bytes，SHA-256 `3ba91196246f29d7807f71caf0164888a46dea31c5f893486caa9d8163b45b0f`。
- GUI 包 `CommBox-0.11.10-Windows-x64-GUI.zip`：7,891,763 bytes，SHA-256 `5ea63fbd1f90d754755111637d5a59aabc41df9aac8f03077b695308218e218f`。
- 完整包包含 CommBox、CommBox-CLI、VirtualCOM-GUI、VirtualCOM、说明文档和 SHA256SUMS。
- GUI 包包含 CommBox 主程序、说明文档、GUI 包说明和 SHA256SUMS。
- 两个 ZIP 均已展开检查；所有 SHA256SUMS 条目匹配。
- Windows 构建日志确认 CLI 与 VirtualCOM 版本检查通过，ZIP-only 脚本跳过 7z 并完成 SHA256 校验。

### Linux / macOS

- Linux AMD64 / ARM64 的 tar.gz 均包含对应架构 ELF 可执行文件和手册；二进制架构已检查。
- Linux AMD64 二进制执行 `--version` 返回 `0.11.10`；ARM64 二进制确认是 AArch64，当前 x86_64 验收容器无法直接执行。
- macOS Intel / Apple Silicon DMG 均已检查 UDIF `koly` trailer；DMG 的实际挂载与 GUI 启动尚未完成。

## 3. Recorder 性能

最新 CI 使用 `-benchtime=5s -count=2`，实测：

| 样本 | 吞吐 |
| --- | ---: |
| 1 | 8,431 events/s |
| 2 | 9,186 events/s |

两次均低于既定的 10,000 events/s 目标。本轮只确认 benchmark 可重复运行，不将 10,000 events/s 标记为通过。此前记录的 16,158 events/s 与本轮结果存在明显差异，需要在记录 CPU 型号与负载的受控环境中复测，再决定是否需要优化。

## 4. Windows ZIP-only 策略

Windows Runner 的 bsdtar 在 7z 压缩时曾以异常退出码 `-1073741819` 退出。现已从压缩脚本中移除 tar/7z 调用、7z 校验函数及相关临时产物。正式交付只要求：

1. 完整 Windows ZIP；
2. GUI 专用 ZIP；
3. 两个 ZIP 的文件清单与 SHA256 校验。

7z 不再参与构建或正式发布门槛。

## 5. 尚未完成的正式发布验收

- Windows 与 macOS 交互式 GUI 实机启动、诊断包导出、关闭冒烟测试。
- 真实串口设备收发 / loopback 验收。
- 生产 50 MiB 阈值下的长时间、多卷压力测试。
- Recorder 10,000 events/s 目标的受控复测与性能结论。
- 失败批次 sidecar 的人工恢复流程验证；不自动盲目重放提交结果不确定的批次，以避免重复写入。
- 完成代码审查。

## 6. 发布状态

- SQLite v1.6.0 代码与自动化测试：CI 通过。
- 五平台构建：通过。
- Windows ZIP 内容与 SHA256：通过。
- 正式 GitHub Release：未创建。
- 正式 Tag：未创建。
- main 合并：未执行。
- 当前 PR #7 为 Draft，等待剩余验收与审查后再转 Ready。
