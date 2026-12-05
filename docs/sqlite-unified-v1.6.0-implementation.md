# CommBox / VirtualCOM — SQLite 统一数据库 v1.6.0 实施记录

> 本文区分底层代码、自动化测试、生产路径接入和正式发布状态。当前分支已通过本轮 Linux Race 与 Windows CI，但尚未完成生产收发路径切换，不代表 v1.6.0 已端到端完成。

## 范围与约束

- 仅修改 `xiaolengWangWang/serial-tool`，不修改 Modbus、S7 或 OPC UA 项目。
- 适用 CommBox 与 VirtualCOM。
- 数据库规范版本：v1.6.0；产品版本另行按 SemVer 管理。
- 不提前创建正式 tag 或发布安装包。
- 保留历史数据库读取与迁移能力：旧库只读查看；迁移必须复制到新库，校验完成前不修改或删除源库。
- 新库拒绝把未版本化的旧库当作 v1.6 库直接打开；需要通过显式迁移入口导入，不做原位破坏性升级。

## v1.6.0 目标

1. `modernc.org/sqlite v1.60.1`。
2. 单写连接池、有界只读连接池；RWMutex、WAL、foreign_keys、busy_timeout、query_only、StrictPragmas。
3. 4096 条有界写队列；100 条或 150ms 批量提交；队满拒收可观测。
4. `sessions`、`events`、`event_payloads`；跨卷会话使用稳定 `session_uid`。
5. 热数据与原始报文 BLOB 分离。
6. 50,000,000 字节自动切卷，先准备、验证新卷再切换。
7. 异步 gzip 归档、完整性检查、SHA-256 校验及恢复。
8. 关闭时停止接收、排空队列、提交末批；失败批次必须可恢复。
9. 本地 `.ai.json` 诊断包，默认 100,000 字节上限和敏感字段脱敏。
10. AI 查询只开放受限只读 SQL，不允许写入、DDL、多语句和任意文件访问。
11. 历史数据库只读读取与显式迁移；源库不原位修改。

## 当前代码基线

- 驱动已升级为 `modernc.org/sqlite v1.60.1`。
- Go 模块依赖已按 `go mod tidy` 结果同步。
- 新 Schema、单写/只读连接池、批量 Recorder、事件查询、FTS5、归档/恢复和旧库迁移底层能力已提交。
- 历史分析仍保留旧版 `received_data` 读取路径；尚未完成与 v1.6 新卷的统一历史查询。
- `core/engine.go` 仍通过旧 `Store` 同步写入；v1.6 Recorder 尚未接入串口、TCP/UDP、HTTP 和 VirtualCOM 的生产收发路径。
- 当前自动归档函数可执行 gzip 与哈希验证，但尚未接入后台异步归档调度、保留策略和自动恢复流程。
- 尚未实现 50 MB 自动切卷、`.ai.json` 诊断包与受限 AI SQL 执行层。
- 因此本分支当前是 v1.6 底层基础实现，不得标记为完整生产实现。

## 阶段状态

| 阶段 | 内容 | 状态 |
|---|---|---|
| 1 | 驱动升级、模块一致性、Linux Race / Windows CI | **已通过** |
| 2A | Schema、索引、FTS5、触发器、视图、版本保护 | **已通过本轮 CI** |
| 2B | 旧库只读识别、复制迁移、SHA-256 与完整性校验 | **代码已提交，已纳入本轮 CI** |
| 2C | 单写连接、有界只读连接、StrictPragmas、事务保护 | **已通过本轮 CI** |
| 2D | v1.6 Store 接入 Engine 和所有生产收发路径 | 未完成 |
| 3 | 队列失败批次持久化恢复、关闭排空和异常恢复验收 | 部分完成；失败批次当前保存在内存，尚未落地恢复 sidecar |
| 4 | 50 MB 自动切卷、跨卷会话和历史统一查询 | 未完成 |
| 5 | 异步归档调度、保留策略、恢复演练 | 部分完成 |
| 6 | `.ai.json` 诊断包、脱敏、只读 SQL 安全执行 | 未完成 |
| 7 | 10,000 条/秒压测、Windows GUI、真实串口验收 | 未完成 |

## 已实现底层能力

### Schema 与连接池

代码：`core/recorder/schema.go`、`core/storage_v16.go`

- 建立版本表、STRICT `sessions` / `events` / `event_payloads`、索引、FTS5、触发器和管理视图。
- 单写连接最大 1；桌面只读连接池最大不超过 4。
- 写连接启用 WAL、foreign_keys、busy_timeout、synchronous=NORMAL；读连接使用只读 URI 与 query_only。
- `OpenUnifiedDB` 拒绝将旧版未版本化数据库当作新库打开，不修改旧文件。

### 异步 Recorder

代码：`core/recorder_v16.go`

- 4096 条有界队列；最多 100 条一批；150ms 定时刷新。
- 入队复制 payload，避免调用方复用接收缓冲区导致报文变化。
- 批量事务写热表与 BLOB 冷表。
- SQLite busy/locked 有界重试；提交结果不确定时不盲目重放。
- 失败批次保留在内存并可通过 `FailedEvents()` 读取；进程崩溃后的 sidecar 持久化恢复尚未完成。

### 历史数据库迁移

代码：`core/legacy_migrate_v16.go`

- 旧库通过只读连接打开；仅迁移已关闭且 WAL 已稳定的旧库。
- 迁移复制到 v1.6 数据库，源库不修改、不删除。
- 以源文件指纹登记迁移记录；相同源重复导入幂等，源文件内容变化则拒绝覆盖式重复导入。
- 迁移核对会话、事件、载荷数量、BLOB 字节数、SHA-256 和数据库完整性。
- 旧库只读查看路径仍由现有历史分析模块承担；v1.6 与旧库统一查询尚未完成。

### 事件查询与归档

代码：`core/query_v16.go`、`core/archive_v16.go`

- 事件列表只读热数据；原始 BLOB 通过分卷标识和事件 ID 单独读取。
- 游标绑定分卷 ID；FTS 查询参数化并限制结果数。
- gzip 归档带源文件与压缩文件 SHA-256 清单；恢复时检查大小、哈希、Schema 和 SQLite integrity_check。
- 当前为可调用的归档/恢复基础函数，不是自动异步归档服务。

## 本轮 CI

- Windows：`go mod tidy -diff`、`go test` 通过。
- Linux：`go mod tidy -diff`、`go test -race`、`go vet` 通过。
- Run：`47520770716`
- CI 只证明当前提交的自动化测试通过，不替代生产路径、压力测试、GUI 和真实串口验收。

## 合并 main 的准入门槛

1. 先完成 v1.6 Store 对 Engine 的生产接入；所有收发路径只做有界入队，不执行 SQLite 同步写。
2. 确保 `recordEvent`、TX/RX、HTTP 请求/响应、TCP 多连接、UDP、VirtualCOM 后台会话均有稳定会话 UID 和正确事件方向。
3. 实现 50 MB 预建切卷；切卷期间旧卷排空、WAL checkpoint 完成后再切换，不能丢事件。
4. 旧库历史查看、显式迁移、重复导入、损坏源和中断恢复均有自动化测试。
5. 失败批次必须有崩溃后可恢复的持久化 sidecar，不能只留在内存。
6. 自动异步归档、保留策略、SHA-256 校验和恢复流程通过故障注入测试。
7. `.ai.json` 脱敏与只读 SQL 安全边界通过测试。
8. Linux Race、Windows CI、压力测试、Windows GUI 和真实串口验收全部通过。

满足以上门槛后再创建 PR 合并 `main`；合并不等同于正式发布，产品 tag 和安装包另行验收。