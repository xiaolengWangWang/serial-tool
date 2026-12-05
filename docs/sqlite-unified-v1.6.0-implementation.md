# CommBox / VirtualCOM — SQLite 统一数据库 v1.6.0 实施记录

> 本文跟踪 `serial-tool` 仓库的实际实施与验收状态。设计规范来自《工业调试工具系列 SQLite 统一数据库设计报告 v1.6》。本文件不把计划项描述为已完成。

## 范围与兼容原则

- 仓库：`xiaolengWangWang/serial-tool`。
- 适用组件：CommBox 与 VirtualCOM 数据采集记录。
- 不扩展到 Modbus AI Studio、S7 AI Studio 或 OPC UA AI Studio。
- 保留现有 `serial-data-*.sqlite3`、`commbox-settings.sqlite3` 与现有数据库分析入口；迁移必须可重复执行，旧库只读分析不能被破坏。
- 数据库规范版本为 `v1.6.0`；产品版本与数据库规范版本独立管理，完成验收后再确定下一产品 SemVer。
- 先在独立分支实现、测试和审查，不直接修改 `main`，不提前创建正式 tag。

## v1.6 目标

1. 统一 `modernc.org/sqlite v1.60.1`，使用驱动名 `sqlite`。
2. 单写连接池和有界只读连接池；连接池分别配置 WAL、foreign_keys、busy_timeout、query_only、synchronous 与连接回收。
3. 写入队列容量 4096；每批最多 100 条；最长等待 150ms。队满拒收新记录并统计，不阻塞串口收发线程。
4. 采用 `schema_migrations`、`sessions`、`events`、`event_payloads`；`session_uid` 跨卷稳定，整数 ID 仅在单卷内有效。
5. 事件热表不携带原始 BLOB；原始报文按需从冷表读取。
6. 按 50,000,000 字节逻辑数据库阈值滚动；先创建并验证新卷，再切换写入；旧卷 checkpoint 不完整时保留数据库及 WAL。
7. 异步归档，默认 gzip，SHA-256 校验；归档默认保留 10 份，解压缓存默认 3 份。
8. 关闭时停止接收、排空已接收队列、提交最后一批并返回错误；不把 accepted 当作 committed。
9. 提供大小不超过 100,000 字节的 `.ai.json`；默认脱敏设备地址和原始载荷。
10. AI 查询只允许受限查询接口，不向模型暴露任意 SQL 写权限。

## 现状基线（实施前）

- SQLite 驱动为 `modernc.org/sqlite v1.57.0`。
- `core/storage.go` 使用单一 `*sql.DB` 与同步逐条 INSERT；单个 Store mutex 同时保护采集、会话和查询。
- 采集表为 `sessions` 与 `received_data`，原始 BLOB 和文本位于同一表。
- 按日期及 100 MiB 数据库族大小滚动；尚无 v1.6 批量写队列、50 MB 新卷切换与已验证归档流程。
- `core/database_analysis.go` 依赖旧 `received_data` schema；迁移期间必须继续支持旧库分析。

## 分阶段实施

| 阶段 | 内容 | 验收 |
|---|---|---|
| 1 | 驱动升级、连接池配置、CI 基线 | Linux race 与 Windows 测试 |
| 2 | 新 schema、版本迁移、旧库兼容 | 空库/旧库/重复迁移/中断恢复测试 |
| 3 | 4096 队列、100 条批次、150ms flush、计数和关闭排空 | 队满、部分失败、关闭、竞态测试 |
| 4 | 热冷分离、会话跨卷 UID、游标查询、FTS5 | 分卷关联、FTS 增删改与重建 |
| 5 | 50 MB 预建新卷、WAL checkpoint、异步 gzip、SHA-256 | checkpoint busy、归档损坏、恢复测试 |
| 6 | AI 诊断包、只读受限查询 | 脱敏、100 KB 字节上限、SQL 注入测试 |
| 7 | 压测与正式发版 | 10,000 条/秒突发测试、Windows GUI 与真实串口验证 |

## 当前实施记录

- 阶段 1：SQLite 1.60.1 与 CI 基线已提交；首次 CI 暴露现代c SQLite 间接依赖图需同步更新，已按系列仓库 v1.60.1 依赖版本修正，等待复验。
- 阶段 2：新增独立 v1.6 数据库打开器、单写/有界只读池、StrictPragmas、版本化 STRICT schema、索引/FTS5/触发器/视图及旧库只读导入器。
- 旧库迁移采用新目标库导入，不原位改名或覆盖旧表；导入按源文件 SHA-256 指纹防重复，迁移期间检测源文件变化，原始 BLOB 分离写入 event_payloads。
- 阶段 2 测试已新增：空库建表、只读池、旧库目标保护、带/不带扩展列的历史库导入、载荷校验、FTS、幂等和源文件变更保护；CI 通过前不标记验收完成。
- 阶段 3：新增 `UnifiedEvent`、`InsertEventsBatch` 与 `UnifiedRecorder`；队列 4096、批量 100、150ms 刷新、接收/拒收/提交计数、关闭排空与失败批次留存。新增批事务、冷热分离、RTT 微秒精度、队列容量、并发关闭等测试；Linux Race 与 Windows 测试已通过。
- 阶段 3 尚未接入 Engine 的生产收发路径；现有 `Store.Record` 和虚拟串口记录仍使用旧表，必须在下一阶段完成统一存储切换与 UI 历史查询兼容后，才算端到端完成。
- 阶段 4：新增 `QueryEventsCursor`、`GetEventPayload`、`SearchEventsFTS`；列表查询仅读热表、载荷按分卷与事件 ID 单独读取、游标校验分卷归属、FTS 参数绑定及 500 条硬上限。Linux Race 与 Windows 全量测试已通过。
- 阶段 4 尚未完成多卷管理器、跨卷汇总和 UI 历史记录页面切换；现有 Engine 生产收发路径仍需切换到 v1.6 Recorder。
- 阶段 5–7 尚未实施。
