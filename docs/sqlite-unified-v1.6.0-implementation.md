# CommBox / VirtualCOM — SQLite 统一数据库 v1.6.0 实施记录

> 本文只记录 `xiaolengWangWang/serial-tool` 的实际代码状态。设计依据为《工业调试工具系列 SQLite 统一数据库设计报告 v1.6》。计划、代码已提交、CI 通过和生产路径已接入是不同状态，不混写。

## 范围与发布约束

- 仅修改 `xiaolengWangWang/serial-tool`，不修改 Modbus、S7 或 OPC UA 项目。
- 适用 CommBox 与 VirtualCOM。
- 数据库规范版本：v1.6.0；产品版本另行按 SemVer 管理。
- 只在独立开发分支实施；代码、测试和安装包验收完成前，不合并 `main`、不创建正式 tag。
- 历史 `serial-data-*.sqlite3` 文件必须保持可读；旧库转换在独立目标文件中完成，不原位破坏旧库。

## v1.6.0 目标

1. `modernc.org/sqlite v1.60.1`，驱动名 `sqlite`。
2. 单写连接池、有界只读连接池；WAL、foreign_keys、busy_timeout、query_only、StrictPragmas。
3. 4096 条有界写队列；100 条或 150ms 批量提交；队满拒收必须可观测。
4. `schema_migrations`、`sessions`、`events`、`event_payloads`；跨卷会话用 `session_uid` 关联。
5. 热表不存原始 BLOB；原始字节按需从 `event_payloads` 读取。
6. 50,000,000 字节逻辑阈值切卷；先准备和验证新卷，再切换。
7. 异步归档、gzip、SHA-256 校验；默认保留 10 份归档、3 份解压缓存。
8. 关闭时停止接收、排空队列、提交末批并返回未提交错误。
9. 本地 `.ai.json`，默认 100,000 字节上限和敏感字段脱敏。
10. AI 只使用受限只读查询，不允许任意 SQL 写操作。

## 当前代码基线

- 驱动已升级为 `modernc.org/sqlite v1.60.1`。
- Go 模块依赖已按 `go mod tidy` 结果同步；Windows/Linux 的换行规范已固定。
- 原生产存储仍位于 `core/storage.go`：同步逐条写入旧版 `sessions` / `received_data`，当前使用的滚动阈值仍是旧实现。
- `core/database_analysis.go` 当前仍按旧版 `received_data` schema 查询。
- 因此，新 Schema 与迁移工具目前属于独立底层能力，尚未接入 Engine 的生产收发路径；不能宣称 v1.6.0 已端到端完成。

## 分阶段实施与真实状态

| 阶段 | 目标 | 当前状态 |
|---|---|---|
| 1 | 驱动升级、模块一致性、Linux Race / Windows CI | **已通过**：Run 47514579171 |
| 2A | 新库 Schema、版本迁移、索引、FTS5、触发器和视图 | 已提交代码；等待本轮完整 CI |
| 2B | 旧库只读识别、复制迁移、载荷校验和目标发布保护 | 已提交代码；等待本轮完整 CI |
| 2C | 单写池、有界只读池、StrictPragmas、读写回调 | 已提交代码；等待本轮完整 CI |
| 2D | 新 Store 接入生产收发、旧库与新库统一历史分析 | **未完成** |
| 3 | 4096 队列、100 条批次、150ms flush、关闭排空和失败批次保留 | 未实施 |
| 4 | 热冷数据生产写入、跨卷 UID、游标、FTS 查询接入 | 未实施 |
| 5 | 50 MB 预建切卷、WAL checkpoint、异步归档和恢复 | 未实施 |
| 6 | `.ai.json`、脱敏和受限 AI 查询 | 未实施 |
| 7 | 10,000 条/秒压测、Windows GUI、真实串口验收和正式发版 | 未实施 |

### 已提交的阶段 2A：Schema

代码：`core/recorder/schema.go`

- `CurrentSchemaVersion = 1`，建立 `schema_migrations`。
- 建立 STRICT `sessions`、`events`、`event_payloads`。
- 建立会话、事件索引，FTS5 外部内容索引、维护触发器和三个管理视图。
- `Migrate` 只初始化空库或验证已知 v1.6 库；检测到旧 `received_data` 库时拒绝原位迁移；未知或未来 schema 不自动覆盖。

### 已提交的阶段 2B：旧库迁移

代码：`core/recorder/legacy_migrate.go`

- `DetectSchema` 只读识别旧库与 v1.6 库。
- `MigrateLegacyFile` 将已关闭、已检查点的旧库复制到独立目标文件；源文件以只读方式打开。
- 将旧会话映射为稳定 `session_uid`；将旧报文拆分为热表 `events` 与冷表 `event_payloads`。
- 迁移后重建 FTS，核对会话/事件/载荷数量、载荷字节数、载荷 SHA-256、integrity_check 和 foreign_key_check。
- 目标库执行 WAL checkpoint 并关闭后，以不覆盖既有目标的方式发布。
- 如果源库存在非空 WAL/SHM 文件，迁移会拒绝执行；必须先确保旧库已关闭并完成检查点。
- 当前 SHA-256 是原始载荷序列的摘要，不是整个 SQLite 文件的摘要；本实现尚未做生产数据批量迁移演练。

### 已提交的阶段 2C：连接池

代码：`core/recorder/pools.go`

- 单写连接池：最大连接数 1。
- 桌面读池：最大连接数不超过 4，空闲连接不超过 2，空闲回收 5 分钟。
- Web 读池配置作为通用 Profile 保留；本次 CommBox 生产路径仍是桌面应用。
- 写池启用 WAL、foreign_keys、busy_timeout、synchronous=NORMAL；读池使用只读 URI 与 query_only。
- 使用 `sqlite.StrictPragmas(true)`；`WithRead` 默认 3 秒并要求在回调内消费、关闭 Rows；`WithWrite` 只有提交成功才返回成功。
- 当前池尚未替换 `core/storage.go` 中的旧 Store。

## 本轮验收门槛

- Linux：`go test -race -count=1 -timeout=10m ./...` 与 `go vet ./...`。
- Windows：`go test -count=1 -timeout=10m ./...`。
- Schema 测试：空库初始化、重复迁移、外键、FTS、计数器、视图、旧库拒绝原位迁移、未来版本保护。
- 旧库迁移测试：源文件不变、目标文件不覆盖、WAL 未检查点拒绝、载荷数量/长度/SHA-256 一致、Windows 与 Unix URI。
- 任何一项失败都先修复再复验；CI 全绿也只代表已提交代码通过自动化测试，不代表生产收发路径已经切换。

## 下一步

1. 等待阶段 2A–2C 本轮 Linux Race 与 Windows CI 完成，修复所有失败。
2. 将 `core/storage.go` 的会话和报文写入切换到 v1.6 Recorder；采集线程只做有界入队，不执行 SQLite 写入。
3. 将 `core/database_analysis.go` 改为同时读取旧版与 v1.6 schema，历史旧库只读。
4. 完成生产路径集成和旧库兼容测试后，再进入批量异步写入阶段。
