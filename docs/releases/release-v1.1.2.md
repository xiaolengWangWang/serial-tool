# CommBox v1.1.2 — 安装升级与存储可靠性

CommBox v1.1.2 是正式维护版本，重点强化版本元数据一致性、安装升级回归和正式发布流水线。VirtualCOM 继续使用独立版本 v0.2.3，本版不升级 VirtualCOM 模块。

## 版本与发布校验

- CommBox 主版本统一为 v1.1.2。
- Windows PE VERSIONINFO、macOS Info.plist 和 Linux CLI 的 Windows 版本资源与核心版本号保持一致。
- Windows 版本资源由固定版本的 goversioninfo v1.7.0 从 versioninfo.json 生成；构建和测试流程校验实际二进制版本信息。
- 正式发布分支采用 release/commbox-vX.Y.Z 命名，分支版本必须与 core/modes.go 中的版本一致。
- 正式 Release 必须完成五平台构建、Linux Race Detector、平台安装包结构检查和 SHA256 清单生成后才能发布。

## 安装与升级安全

- 保留 Windows 软件内更新的 SHA256 校验和 ZIP 安全校验。
- 更新包限制文件条目数量和解压总量，拒绝路径穿越、符号链接、重复路径及不安全文件类型。
- 更新替换中途失败时回滚已替换文件；用户数据目录不随程序文件替换。
- 自动化回归覆盖更新包校验、替换、回滚、旧文件清理和不支持的软件内安装场景。

## 可靠性与安全修复

- 修复 contextMutex 的非阻塞 TryLock，并补充取消等待后的令牌完整性测试。
- 手动断开事件使用正在关闭的 Session UID，确保 DISCONNECT 事件能关联到原会话。
- 修复 TCP / 串口被动断开后会话未结束的问题：无论 UI 是否在 `StateDisconnected` 后调用 `Disconnect()`，均按原 Session UID 结束会话；断开回调携带连接 epoch，避免旧连接回调误操作新会话。
- 诊断 ZIP 在目标文件系统不支持硬链接时回退到 `O_EXCL` 独占创建复制；保留目标不覆盖语义，并在复制失败时清理不完整文件。
- EngineStore 关闭超时或失败后可安全重试；未提交批次先持久化 Sidecar 并校验 SHA-256，未确认安全前不释放存储 Lease。
- 失败批次 Sidecar 写入和恢复均受 256 MiB 上限约束；新 Sidecar v2 在 JSON 内嵌 SHA-256，恢复和诊断时验证，旧 v1 文件仍可显式恢复但会提示未校验。诊断与归档清单采用有界普通文件读取，拒绝符号链接和路径替换。
- 诊断包错误信息中的本机数据目录路径脱敏；设置 JSON 限制 1 MiB，拒绝符号链接，并使用唯一临时文件原子写入，避免固定临时文件名被利用。

## SQLite v1.6.0

- 继续使用 SQLite v1.6.0、Schema v2；本版不修改数据库表结构、卷格式或历史数据布局。
- 保持 50 MiB 自动切卷、跨卷连续查询、封存卷 gzip 归档及 SHA256 清单。
- 保留失败批次显式核对与幂等恢复，不在启动时自动重放失败批次。
- 诊断 ZIP 默认只导出脱敏元数据和完整性检查结果，不包含原始通信载荷、数据库文件、归档文件、设备目标地址、密码或 AI 凭据。
- 不自动迁移、导入、修改或删除旧版不兼容数据库。升级前请备份现场数据。

## 平台安装包

本版正式交付目标为：

- Windows x64：CommBox 完整 ZIP、CommBox GUI ZIP。
- macOS：Intel 与 Apple Silicon DMG。
- Linux：AMD64 与 ARM64 tar.gz。
- 发布附件：CommBox 使用手册及 SHA256SUMS.txt。

macOS DMG 使用当前项目的 ad-hoc 签名策略，未进行 Apple 公证。Linux 提供命令行版本。

## 升级说明

1. 升级前退出所有使用同一数据目录的 CommBox / VirtualCOM 实例。
2. Windows 绿色版可使用软件内更新安装通过 SHA256 校验的 ZIP；无法软件内安装时，下载完整包或 GUI 包手动覆盖。
3. macOS 使用对应架构 DMG 更新；Linux 使用对应架构 tar.gz。
4. 本版不执行旧数据库自动迁移。旧版数据库与当前 SQLite v1.6.0 Schema v2 不兼容时，保留原文件并按独立迁移方案处理。
5. 下载后请依据 SHA256SUMS.txt 校验发布附件。

