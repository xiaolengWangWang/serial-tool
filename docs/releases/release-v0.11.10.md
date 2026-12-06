# CommBox v0.11.10 — 跨平台版本

本版计划提供 Windows x64、macOS Intel/Apple Silicon、Linux AMD64/ARM64 桌面包，并通过全平台发布流程生成 Android APK。Android APK 需在正式发布任务选择 all 范围后构建和签名。

## 更新

- 引入 SQLite v1.6.0 统一事件存储内核，使用全新的 Schema v2：sessions、events、event_payloads、FTS5 和分卷元数据。
- 新数据库格式不兼容旧版数据库；不会自动迁移、导入、改表或删除旧文件。新版使用独立的事件分卷文件。
- Engine 的 TCP、UDP、HTTP、串口和 VirtualCOM 通信事件统一进入异步 Recorder，支持批量事务、写入状态统计和失败批次保留。
- 默认 50 MB 自动切卷，跨卷保持会话 UID，旧卷 gzip 归档并校验 SHA-256。
- 新增 ZIP 支持诊断包，提供数据库完整性、分卷链、失败批次和归档摘要；默认不包含原始报文、设备地址和凭据。
- Windows 提供完整 ZIP 与仅含 CommBox 主程序的 GUI ZIP。7z 为可选格式；若压缩失败，发布仍以已校验 ZIP 交付。
- Android 版延续 0.11.9 的横竖屏布局、中文收发，以及 USB、SPP、BLE 设备选择与帮助说明；正式 APK 由全平台发布任务构建。

## 验证范围

- Windows Go 测试、Linux Race/Vet、macOS 桌面桥接构建通过。
- Windows、Linux AMD64/ARM64、macOS Intel/Apple Silicon 五个平台桌面包已构建，Artifact SHA-256 和压缩完整性已校验。
- SQLite Recorder 在 Linux AMD64 CI 环境下，以 6-byte payload 实测 16,158 events/s。
- Android JVM 测试、APK 编译和签名校验需在正式发布工作流的 all 范围内完成。
- Windows/macOS GUI 实机启动、真实串口设备收发、50 MB 长时切卷和多卷压力测试仍需发布前现场验收。

本文件是 v0.11.10 的发布说明草案；当前五平台构建仅为验收附件，尚未创建正式 Tag 或 GitHub Release。
