# CommBox v1.1.2 正式发布验收记录

- 目标版本：CommBox v1.1.2
- VirtualCOM：保持独立版本 v0.2.3
- SQLite：v1.6.0 / Schema v2
- 发布基线：release/commbox-v1.1.2
- 当前审核修复分支：release/commbox-v1.1.2-audit-fixes
- 当前代码提交：fb094286bdb2efec7fb7a26e643be06db229380a（文档更新后；代码修复尚在开发）
- 正式 Tag：未创建
- GitHub Release：未发布
- 说明：CI 通过不等于实机硬件验收通过。未完成的项目必须保留未勾选状态。

## 基线分支历史自动化验收（仅记录，不代表审核修复分支已通过）

- [x] CommBox Ubuntu 24.04 CI（PR #14 基线）
- [x] CommBox Windows 2025 CI（PR #14 基线）
- [x] SQLite Windows CI（原 v1.6.0 基线）
- [x] SQLite macOS CI（原 v1.6.0 基线）
- [x] SQLite Linux Race Detector（原 v1.6.0 基线）
- [x] SQLite Linux 性能基准（原 v1.6.0 基线）

## 审核修复分支自动化验收（必须在代码修复后重新执行）

- [ ] EngineStore Close 超时后可重试关闭
- [ ] Sidecar 持久化失败时 DB 与 Lease 保持
- [ ] Sidecar 已保存后的 DB/Lease 清理重试不重复生成文件
- [ ] Sidecar 写入端 256 MiB 上限与恢复端一致
- [ ] Windows / Windows-Android / Desktop / All 四种发布 scope 校验
- [ ] Windows x64、macOS Intel、macOS Apple Silicon、Linux AMD64、Linux ARM64 全平台 CI
- [ ] Linux Race Detector 与 Go Vet
- [ ] 五平台正式发布构建与安装包完整性
- [ ] 安装包 SHA256、版本元数据及发布清单核对

## 代码修复工作范围

- [ ] EngineStore 关闭状态可重试，超时不提前释放 DB/Lease
- [ ] 失败批次 Sidecar 未成功持久化时不关闭 DB、不释放 Lease
- [ ] Sidecar 写入流式限额与恢复端统一为 256 MiB
- [ ] Release Job 支持四种 scope，并按 Android Job 结果做严格门控
- [ ] 更新历史 SQLite 验收记录，区分历史 CI 与当前审核修复状态

## Windows 实机验收

- [ ] Windows 10/11 x64 安装包解压与首次启动
- [ ] CommBox GUI 主窗口、工作区、串口和 TCP/UDP 页面检查
- [ ] 串口真实设备 TX/RX 回环验证
- [ ] 断线、拔插、重连及异常恢复
- [ ] 软件内更新 SHA256 校验、升级、失败回滚
- [ ] SQLite 数据目录、卷轮换和诊断包导出验证

## macOS 实机验收

- [ ] Apple Silicon DMG 挂载、安装、启动与卸载
- [ ] Intel DMG 挂载、安装、启动与卸载
- [ ] GUI 工作区与串口权限检查
- [ ] 对应 USB/串口设备 TX/RX 验证
- [ ] 断线与重连验证

## SQLite v1.6.0 现场存储验收

- [ ] 持续写入跨越至少三个 50 MiB 卷
- [ ] 切卷期间写入无丢失、无重复
- [ ] 跨卷连续查询按时间顺序返回完整数据
- [ ] 封存卷 gzip 归档可完整解压
- [ ] SHA256 清单校验通过
- [ ] 失败批次显式恢复后幂等，不自动重放不确定提交
- [ ] 诊断包脱敏检查：不包含原始载荷、密码、AI 凭据或数据库文件
- [ ] 诊断包完整性验证及恢复演练通过
- [ ] 旧版不兼容数据库保持原样，不自动迁移、覆盖或删除

## 现场证据

每项实机验收至少记录：测试日期、操作系统版本、设备型号、串口适配器型号、测试步骤、预期结果、实际结果、日志或截图路径、执行人。

## 正式发布授权

只有全部必需的实机验收项目完成、证据归档并经发布负责人确认后，才允许在 GitHub Actions 中执行正式发布工作流，并同时确认 `publish=true` 与 `hardware_acceptance_confirmed=true`。

本清单未勾选的项目不得视为已通过。
