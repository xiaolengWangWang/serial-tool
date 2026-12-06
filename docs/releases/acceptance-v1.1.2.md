# CommBox v1.1.2 正式发布验收记录

- 目标版本：CommBox v1.1.2
- VirtualCOM：保持独立版本 v0.2.3
- SQLite：v1.6.0 / Schema v2
- 验收基线：release/commbox-v1.1.2
- 说明：CI 通过不等于实机硬件验收通过。未完成的项目必须保留未勾选状态。

## 自动化验收

- [x] CommBox Ubuntu 24.04 CI
- [x] CommBox Windows 2025 CI
- [x] SQLite Windows CI
- [x] SQLite macOS CI
- [x] SQLite Linux Race Detector
- [x] SQLite Linux 性能基准
- [ ] 五平台正式发布构建：Windows x64、macOS Intel、macOS Apple Silicon、Linux AMD64、Linux ARM64
- [ ] 安装包文件清单与 SHA256 校验
- [ ] 发布前完整版本元数据检查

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
