# CommBox v1.1.2 正式发布验收记录

- 目标版本：CommBox v1.1.2
- VirtualCOM：保持独立版本 v0.2.3
- SQLite：v1.6.0 / Schema v2
- 代码验证提交：`003046d747abb8e87553737935dfa28d40ec2b2b`
- 审核修复分支：`release/commbox-v1.1.2-audit-fixes`
- PR：[#15](https://github.com/xiaolengWangWang/serial-tool/pull/15)，Open / Draft，目标分支 main
- main 验收基线：`c963803c68f67efc467637ed58e6bee789566b15`
- 代码验证提交 `003046d` 相对 main 领先 56 个提交、落后 0 个提交；其后仅追加验收文档提交，产品代码未变化。
- 独立 PR Review：尚无 Review submission 或 inline review thread
- 正式 Tag：未创建
- GitHub Release：未发布

> 本记录区分自动化验收、构建产物静态检查和现场人工验收。CI 通过不代表 GUI、真实串口或现场硬件验收通过。

## 自动化验收

| 工作流 | Run ID | 结果 |
| --- | ---: | --- |
| CommBox CI Push（Windows 2025 / Ubuntu 24.04） | 47752973355 | 通过 |
| CommBox CI PR（Windows 2025 / Ubuntu 24.04） | 47752980133 | 通过 |
| SQLite v1.6.0 PR（Windows / macOS / Linux Race / Linux Throughput） | 47752980138 | 通过 |
| Build and release Push（五平台 + Race Detector） | 47752973540 | 通过 |
| Build and release PR（Windows AMD64 构建） | 47752980316 | 通过 |

自动化回归覆盖：
- `EngineStore.Close` 在 Recorder 超时后可再次关闭。
- Sidecar 写入失败时保留数据库和 Lease；写入条件恢复后可重试关闭（Unix 专项测试）。
- Sidecar 已持久化但 Lease 清理失败时，重试不会重复生成 Sidecar（Unix 专项测试）。
- Sidecar v2 内容被篡改时 SHA-256 校验拒绝恢复。
- Sidecar v1 仍可显式恢复，但返回 `checksum_verified=false` 并附带未验证警告。
- Sidecar 写入上限、超限拒绝和临时文件清理；写入端和恢复端使用同一 256 MiB 上限常量。
- 生产 50 MiB 阈值连续切卷、跨卷查询、归档链与失败批次恢复回归。
- Windows、Linux、macOS 全量测试；Linux Race Detector；Go Vet；SQLite 吞吐和 UID 基准。

**仍未完成的自动化项：** 四种正式发布 scope（`windows`、`windows-android`、`desktop`、`all`）尚未分别通过 workflow_dispatch 实际演练。目前只完成工作流条件和 Job 依赖的代码复核，不将静态检查等同于四种 scope 的运行验收。

## 五平台 Actions 构建产物

来源：Build and release Push Run `47752973540`，代码提交 `003046d`。以下为下载后的外层 Artifact ZIP SHA-256，均与 GitHub Artifact 元数据 digest 完全一致，且全部通过 ZIP CRC 检查。

| 平台 | Artifact ID | 大小（bytes） | Artifact ZIP SHA-256 |
| --- | ---: | ---: | --- |
| Windows x64 | 16031580096 | 23525408 | `ce0d0249d133626080a343402568e7d7299975f7928f724709145a5bc05eadc6` |
| macOS Intel | 16029864724 | 5957641 | `b934927581577250df3f75f08da3e3d8d4d1d173ac92400c550ea9097b761b60` |
| macOS Apple Silicon | 16030577967 | 5500718 | `767422d5ffd46bb6d58bc54c7d57586197fb6072544464ce0b08e178df8d4c23` |
| Linux AMD64 | 16030577841 | 7939196 | `329018c362773548ed9118f108da880b47bfb7d0ec965b78feb85820d6aa60d2` |
| Linux ARM64 | 16031515480 | 7489363 | `2bfc98527fbe082a33a51cab2c09db48183e0b3cbf9146496746613b30db435d` |

产物内容检查：
- Windows 完整 ZIP：7 项内部 SHA-256 全部匹配，包含 CommBox、CommBox-CLI、VirtualCOM-GUI、VirtualCOM 和使用文档。
- Windows GUI ZIP：5 项内部 SHA-256 全部匹配，包含 CommBox 主程序和对应文档。
- Linux AMD64 / ARM64 tar.gz 均包含对应架构的静态链接 ELF 二进制和 `CommBox-Manual.md`。
- Linux AMD64 实际执行 `-version` 返回 `1.1.2`；AMD64 / ARM64 二进制均为 Go 1.26.0，构建元数据包含 SQLite 驱动 `modernc.org/sqlite v1.60.1`。
- macOS Intel / Apple Silicon DMG 均具有合法 UDIF `koly` trailer；原生 macOS Runner 已执行 DMG 验证、只读挂载、App 可执行文件、Applications 链接、Info.plist 版本和 codesign 校验。
- macOS 当前使用 ad-hoc 签名，未进行 Apple 公证。
- 本轮只生成 Actions 预览产物；正式 Release 的统一 `SHA256SUMS.txt` 发布清单尚未生成，不能视为正式发布附件。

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

当前分支名带有 `-audit-fixes` 后缀，不符合正式发布工作流要求的精确分支名 `release/commbox-v1.1.2`。PR #15 仍保持 Draft，尚未合并；本阶段不创建正式 Tag、不发布 GitHub Release。只有全部必需人工验收完成并获得发布授权后，才从已验收 main 创建正式发布分支，并同时满足 `publish=true` 与 `hardware_acceptance_confirmed=true`。
