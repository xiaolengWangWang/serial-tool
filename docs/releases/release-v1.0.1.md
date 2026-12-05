# CommBox v1.0.1 — Windows x64 维护更新

- 将 SQLite 驱动升级为纯 Go 的 `modernc.org/sqlite v1.60.1`。
- 保留 v1.0.0 的串口与网络调试功能，以及经过验证的 ZIP 和 7z 打包流程。
- 本版的日常采集仍使用现有数据库格式。SQLite v1.6 的新事件库、自动切卷和诊断包仍在开发，现有记录无需迁移。

Windows x64 提供完整包和 GUI 包，每种均有 ZIP 和 7z 格式。完整包包含命令行工具和 VirtualCOM。下载后可用发布页的 SHA-256 清单核对文件。
