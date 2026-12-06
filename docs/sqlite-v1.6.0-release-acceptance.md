# CommBox / VirtualCOM v1.6.0 — 桌面构建验收记录

- 日期：2026-12-06
- 仓库：`xiaolengWangWang/serial-tool`
- 分支：`feature/sqlite-unified-v1.6.0-implementation`
- 验收提交：`19bf2a148e5d197bc3ccf7b3159dcedb899b504c`
- SQLite CI：[47596031950](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47596031950) — success
- 桌面包构建：[47596031955](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47596031955) — success

## 1. CI 结果

| 平台/任务 | 结果 |
| --- | --- |
| Windows x64 Go tests | 通过 |
| Linux Race detector | 通过 |
| Linux Go vet | 通过 |
| macOS desktop bridge build | 通过 |
| Windows x64 package | 通过 |
| Linux AMD64 package | 通过 |
| Linux ARM64 package | 通过 |
| macOS Intel DMG | 通过 |
| macOS Apple Silicon DMG | 通过 |
| Android | 本轮 push workflow 按条件跳过 |

## 2. Artifact 校验

以下 SHA-256 是 GitHub Actions Artifact ZIP 的摘要，并已从下载文件重新计算核对。

| Artifact | 大小（bytes） | SHA-256 |
| --- | ---: | --- |
| `release-windows-amd64` | 23,398,980 | `10ce447b5d0c0d47a3ffbb424f1225bc3b346f0dd02a5d1509ac2266c75b585f` |
| `release-linux-amd64` | 7,909,307 | `ca66643a06befa18d8f7dade316df3cf06e866329dd9fe08ee441463776b0f8d` |
| `release-linux-arm64` | 7,461,764 | `4dc2636f313bdbc455b375587b2ae5ac51fd90e55d09681e00d4a622500da760` |
| `release-darwin-amd64` | 5,894,453 | `7a2f8e90c96d81aceb5fda78eae4a541aed5728d3d36994c5172febabd70fad6` |
| `release-darwin-arm64` | 5,443,768 | `31104cec8d5452fa199d2026b2ff1bab7f11e398ded086751ac25bed5b0e7ec0` |

### Windows ZIP 内容

- `CommBox-0.11.10-Windows-x64.zip`：包含 CommBox、CommBox-CLI、VirtualCOM-GUI、VirtualCOM、说明文档和 SHA256SUMS。
- `CommBox-0.11.10-Windows-x64-GUI.zip`：仅包含 CommBox 主程序、说明文档、GUI 包说明和 SHA256SUMS。
- 两个 ZIP 的 CRC 检查通过，清单中每个文件的 SHA-256 均匹配。

完整 ZIP SHA-256：`63a3518311cd393b39da38d715f1fcfc0864cdf36262172ccb1cabe03d9d4a36`

GUI ZIP SHA-256：`68dd9d6019ccdf424be93331c6afc0580d8d35c337ca11888360c5643db9c2d7`

### Linux / macOS 内容

- Linux AMD64、ARM64 外层 ZIP CRC 通过；内含对应架构的 ELF 可执行文件、tar.gz 和手册。
- Linux tar.gz 均包含可执行文件与手册；AMD64 二进制执行 `--version` 返回 `0.11.10`。
- macOS Intel 与 Apple Silicon DMG 外层 ZIP CRC 通过，DMG 均包含 UDIF `koly` trailer 标记。

## 3. 7z 回退行为

Windows Runner 的 `C:\Windows\System32\tar.exe`（bsdtar 3.8.9）在生成完整 7z 和 GUI 7z 时异常退出，退出码为 `-1073741819`。

回退行为已验证：

1. 完整 ZIP 与 GUI ZIP 先生成并完成 CRC/SHA256 校验。
2. 完整 7z 或 GUI 7z 失败仅输出 Warning。
3. 删除失败的 7z 临时产物，不把损坏附件上传。
4. 重置已处理的可选原生命令退出状态。
5. Windows job 继续上传两个 ZIP，最终构建成功。

因此，`.7z` 现在是可选格式；ZIP 是正式必需交付格式。

## 4. 尚未完成的正式发布验收

- 10,000 条/秒持续写入压力测试与长时间稳定性测试。
- Windows GUI 与 macOS GUI 的实际启动、导出诊断包和关闭冒烟测试。
- 真实串口设备收发验收；CI 中的可选 VirtualCOM provider live test 尚未作为本轮必跑门槛。
- 失败批次 sidecar 的启动后恢复策略；当前仅确保失败批次可持久保留并被诊断包汇总，不自动盲目重放。
- AI `.ai.json` 诊断查询是独立需求，不属于当前 ZIP 支持诊断包验收。

## 5. 发布状态

- 桌面包构建与校验：通过。
- 正式 GitHub Release：未创建。
- 正式 Tag：未创建。
- main 合并：未执行。
- 当前 Artifact 仅用于验收，不视为正式发行版。
