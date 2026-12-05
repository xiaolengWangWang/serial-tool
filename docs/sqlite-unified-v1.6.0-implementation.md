# CommBox / VirtualCOM — SQLite 统一数据库 v1.6.0 实施记录

> 本文只记录 \`xiaolengWangWang/serial-tool\` 的实际代码状态。设计依据为《工业调试工具系列 SQLite 统一数据库设计报告 v1.6》。计划、代码已提交、CI 通过和生产路径已接入是不同状态，不混写。

## 范围与发布约束

- 仅修改 \`xiaolengWangWang/serial-tool\`，不修改 Modbus、S7 或 OPC UA 项目。
- 适用 CommBox 与 VirtualCOM。
- 数据库规范版本：v1.6.0；产品版本另行按 SemVer 管理。
- 只在独立开发分支实施；代码、测试和安装包验收完成前，不合并 \`main\`、不创建正式 tag。
- **不兼容之前的 SQLite 数据库**：不读取旧版 Schema、不提供旧库迁移、不在旧库上自动升级。
- 旧数据库文件保留在原位置，不自动删除、不覆盖；新版本必须使用独立的新数据库文件名。

## v1.6.0 目标

1. \`modernc.org/sqlite v1.60.1\`，驱动名 \`sqlite\`。
2. 单写连接池、有界只读连接池；WAL、foreign_keys、busy_timeout、query_only、StrictPragmas。
3. 4096 条有界写队列；100 条或 150ms 批量提交；队满拒收必须可观测。
4. \`schema_migrations\`、\`sessions\`、\`events\`、\`event_payloads\`；跨卷会话用 \`session_uid\` 关联。
5. 热表不存原始 BLOB；原始字节按需从 \`event_payloads\` 读取。
6. 50,000,000 字节逻辑阈值切卷；先准备和验证新卷，再切换。
7. 异步归档、gzip、SHA-256 校验；默认保留 10 份归档、3 份解压缓存。
8. 关闭时停止接收、排空队列、提交末批并返回未提交错误。
9. 本地 \`.ai.json\`，默认 100,000 字节上限和敏感字段脱敏。
10. AI 只使用受限只读查询，不允许任意 SQL 写操作。

## 不兼容策略

- 新版本只接受空 SQLite 文件或具有受支持 \`schema_migrations\` 版本的 v1.6 数据库。
- 旧版 \`sessions\` / \`received_data\` 等无版本结构一律拒绝打开。
- 未知 Schema、损坏文件、不完整版本表和未来版本均明确报错，不尝试修复、转换或覆盖。
- 不提供自动迁移、导入旧库、兼容视图或双 Schema 查询。
- 历史数据如需保留，由用户自行备份旧文件；新版本不负责读取旧文件。

## 当前代码基线

- 驱动已升级为 \`modernc.org/sqlite v1.60.1\`。
- Go 模块依赖已按 \`go mod tidy\` 结果同步；Windows/Linux 的换行规范已固定。
- 新 Schema、异步 Recorder、连接池和查询能力已建立独立实现。
- 原生产存储仍位于 \`core/storage.go\`：当前 Engine 尚未全部切换到 v1.6 Recorder；生产路径接入未完成。
- \`core/database_analysis.go\` 仍使用旧版 \`received_data\` 查询；需要在生产路径切换阶段改为 v1.6 查询。
- 因此当前不能宣称 v1.6.0 已端到端完成，也不能提前发布正式版本。

## 分阶段实施与真实状态

| 阶段 | 目标 | 当前状态 |
|---|---|---|
| 1 | 驱动升级、模块一致性、Linux Race / Windows CI | **已通过**：Run 47518393367 |
| 2A | 新库 Schema、版本检查、索引、FTS5、触发器和视图 | 代码已提交；本轮 CI 通过 |
| 2B | 移除旧库迁移和兼容路径 | 本次按新要求调整，等待 CI |
| 2C | 单写池、有界只读池、StrictPragmas、读写回调 | 代码已提交；本轮 CI 通过 |
| 2D | 新 Store 接入生产收发与 v1.6 历史分析 | **未完成** |
| 3 | 4096 队列、100 条批次、150ms flush、关闭排空和失败批次恢复 | 部分底层代码已提交；仍需可靠性完善 |
| 4 | 热冷数据生产写入、跨卷 UID、游标、FTS 查询接入 | 未完成 |
| 5 | 50 MB 预建切卷、WAL checkpoint、异步归档和恢复 | 未完成 |
| 6 | \`.ai.json\`、脱敏和受限 AI 查询 | 未完成 |
| 7 | 10,000 条/秒压测、Windows GUI、真实串口验收和正式发版 | 未完成 |

### Schema 与连接池

代码：\`core/recorder/schema.go\`、\`core/storage_v16.go\`

- \`CurrentSchemaVersion = 1\`，建立 \`schema_migrations\`。
- 建立 STRICT \`sessions\`、\`events\`、\`event_payloads\`。
- 建立会话、事件索引，FTS5 外部内容索引、维护触发器和管理视图。
- 空库初始化；已知 v1.6 Schema 只验证，不执行旧版本迁移。
- 未版本化且已有业务表的 SQLite 文件明确拒绝，拒绝前以只读方式检查，不修改旧文件。
- 单写连接池最大连接数 1；桌面读池最大连接数不超过 4，空闲连接不超过 2。
- 写池启用 WAL、foreign_keys、busy_timeout、synchronous=NORMAL；读池使用只读 URI 与 query_only。
- 使用 \`sqlite.StrictPragmas(true)\`；读写操作通过受控回调访问。

## 本轮验收门槛

- Linux：\`go test -race -count=1 -timeout=10m ./...\` 与 \`go vet ./...\`。
- Windows：\`go test -count=1 -timeout=10m ./...\`。
- Schema 测试：空库初始化、重复打开、外键、FTS、计数器、视图、旧版无版本 Schema 拒绝且不修改、未来版本保护。
- 不再存在旧库迁移测试、旧库导入记录表或双 Schema 兼容查询。
- 任何一项失败都先修复再复验；CI 全绿也只代表已提交代码通过自动化测试，不代表生产收发路径已经切换。

## 下一步

1. 完成并复验本次“不兼容旧 SQLite”改动。
2. 将 \`core/storage.go\` 替换为 v1.6 Store；Engine、串口、TCP/UDP、HTTP 和 VirtualCOM 的收发事件全部进入有界异步队列。
3. 新数据库采用独立文件名，确保不会误打开或覆盖旧版 \`serial-data-*.sqlite3\`。
4. 将历史分析、会话列表和报文查看全部切换到 v1.6 Schema；不再读取旧表。
5. 完成压力测试、异常退出恢复、Windows GUI 与真实串口验收后，再准备正式发版。
