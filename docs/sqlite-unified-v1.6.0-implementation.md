# CommBox / VirtualCOM — SQLite 统一事件数据库 v1.6.0

> 本文记录新事件数据库的实际代码状态、测试状态和发布门槛。SQLite 规范版本为 v1.6.0；数据库内部 Schema 版本为 2，产品版本另按 SemVer 管理。

## 一、不可兼容决策

本项目采用全新的事件数据库格式，不兼容任何旧版数据库，也不兼容此前 v1.6.0 开发阶段的 Schema v1。

- 不读取旧版 `serial-data-*.sqlite3` 数据库。
- 不迁移、不导入、不自动修复旧表。
- 不保留 `legacy_imports`、旧库查询和迁移 API。
- 新版历史分析只识别 `commbox-volume-*.sqlite3` 事件分卷。
- 旧文件保持原样，不自动删除、不覆盖；新版必须使用新的事件分卷路径。
- 如果调用方把旧数据库路径传给新存储内核，启动直接报不兼容错误，不修改源文件。
- 新 Schema v2 与开发阶段 Schema v1 也不做原位升级；测试样库需重新创建。

本次只修改 `xiaolengWangWang/serial-tool`，适用 CommBox 与 VirtualCOM，不修改 Modbus、S7 或 OPC UA 项目。

## 二、新事件库表结构

### 核心对象

| 对象 | 用途 | 设计要点 |
| --- | --- | --- |
| `schema_migrations` | Schema 版本 | 当前版本为 2；旧版本拒绝打开 |
| `volume_meta` | 分卷身份与状态 | store_uid、volume_id、序号、前序卷、ACTIVE/SEALED 状态 |
| `sessions` | 通信会话 | 稳定 session_uid、协议、传输方式、目标、配置及收发统计 |
| `events` | 统一事件热表 | event_uid、TX/RX/SYS、事件类型、状态、请求关联、连接信息、UTC 时间和 RTT |
| `event_payloads` | 原始报文冷表 | 原始 BLOB 与事件元数据分离 |
| `events_fts` | 全文检索 | 对事件摘要建立 FTS5 索引 |

### 关键字段

**volume_meta**

- `store_uid`：同一存储实例的稳定标识。
- `volume_id`：每个分卷独立 UUID，不依赖文件路径。
- `sequence_no`、`previous_volume_id`：建立分卷顺序关系。
- `state`：ACTIVE、SEALED、ARCHIVED。
- `event_count`、`payload_bytes`：由触发器维护。

**sessions**

- `session_uid`：跨卷稳定会话标识；`id` 只在当前分卷内有效。
- `protocol`、`transport`、`target`、`config_json`：连接上下文。
- `event_count`、`error_count`、`tx_count`、`rx_count`、收发字节数及 RTT 累计值：由事件插入触发器维护。

**events**

- `event_uid`：唯一事件标识。
- `direction`：TX、RX、SYS。
- `event_type`：FRAME、CONNECT、DISCONNECT、ERROR、TIMEOUT、HTTP_REQUEST、HTTP_RESPONSE、STATE、SYSTEM。
- `request_id`：关联请求与响应。
- `transport`、`connection_id`、`endpoint`、`leg`：支持多连接和双向链路定位。
- `created_at`：UTC Unix 毫秒；`rtt_us`：微秒整数，未测量为 NULL，0 µs 是有效值。
- `payload_len`、`summary`、`meta_json`：热表只存检索所需信息。

**event_payloads**

- 以 `event_id` 一对一关联事件。
- 报文列表不读取 BLOB；仅在查看详情、导出或诊断窗口时读取原始字节。
- 不在热表视图中把 BLOB 转成 HEX，避免列表查询放大 IO。

### 索引和统计

- 会话协议/开始时间索引。
- 事件会话/ID、创建时间/ID、请求 ID、异常、方向和连接标识索引。
- FTS5 插入、删除、摘要更新触发器。
- 事件插入触发器同步更新会话计数和分卷事件数；载荷插入触发器更新分卷载荷字节数。
- `v_events_readable` 只暴露热字段和 payload_available。
- `v_session_stats` 读取会话汇总计数。
- `v_recent_errors` 提供最近 500 条异常浏览。

## 三、连接与写入内核

- SQLite 驱动：`modernc.org/sqlite v1.60.1`。
- 单写连接池、有界只读连接池；桌面读池最大连接数不超过 4。
- 启用 WAL、foreign_keys、busy_timeout、query_only 和 StrictPragmas。
- 写入队列容量 4096；100 条或 150ms 触发批量事务。
- 事件元数据与原始 BLOB 在同一事务提交。
- 队列满拒绝新事件并计数；已接收不等于已持久化。
- 确认回滚的瞬时错误有限重试；提交结果不确定不自动重放。
- 关闭时停止接收、排空队列、提交末批并对账。
- 分卷封存后拒绝创建新会话和写入新事件。

## 四、分卷和归档

生产切卷触发阈值为 **50 MiB（52,428,800 字节）**。后台每 500 ms 检查数据库、WAL 和 SHM 文件总大小；该值是自动切卷触发阈值，不是单个事务或报文的硬上限，单次大载荷可能使当前卷超过阈值后再触发切卷。

- 每卷使用独立 `volume_id`，同一存储使用稳定 `store_uid`。
- `session_uid` 跨卷保持不变；事件 ID 和 session 统计计数均为单卷范围。
- `event_count`、`tx_count`、`rx_count`、收发字节数和 RTT 累计值只统计本卷事件，不把上一卷计数复制到下一卷；全生命周期统计需沿分卷链按同一 `session_uid` 汇总。
- 后续分卷通过 `previous_volume_id` 指向前一卷；序号必须连续。

切卷提交流程：

1. 标记 EngineStore 正在切卷，暂停新事件进入旧 Recorder。
2. 排空已接受的事件队列；失败批次必须先保存 sidecar，sidecar 保存失败时停止切卷并暂停写入。
3. 从旧卷读取完整会话快照。
4. 在 `.sqlite3.pending` 临时路径创建候选卷并恢复会话元数据。
5. 对候选卷执行 WAL TRUNCATE checkpoint，关闭数据库连接并清理空 sidecar。
6. 将候选卷原子重命名为正式分卷文件。
7. 重新打开新卷并启动 Recorder。
8. 封存旧卷，切换 EngineStore 的活动数据库。
9. 将旧卷压缩为 gzip，并生成包含 SHA-256 的归档清单。

未完成发布的 `.pending` 文件不参与正式分卷链；启动恢复时会清理这些临时文件。只有正式文件名代表已发布分卷。归档失败不删除源数据库，后台会重试；归档异常通过诊断状态暴露。

## 五、AI 诊断包

目标文件：本地 `.ai.json`，默认最终 UTF-8 序列化大小不超过 100,000 字节。

内容范围：

- 格式版本、store_uid、volume_id、UTC 时间范围。
- 会话统计、事件总量和收发统计。
- 按频次排序的前 20 个异常组，含首次/末次发生时间。
- 最多 10 个故障窗口；每个窗口限定在同一会话，包含异常前后各 5 条事件。
- 优先按 request_id 关联请求和响应。
- 默认脱敏设备地址、连接信息和原始载荷；用户显式选择后才按字段和字节上限加入。
- 超出大小上限时保留统计、明确截断标记，不静默裁剪关键字段。
- 诊断包生成仅保存本地，不等于外发。

AI 查询使用参数化的只读诊断接口，不开放任意 SQL、DDL、多语句和文件访问。每次查询限制分卷、会话、执行时间、200 行和响应字节数。

## 六、当前实施状态（2026-12-06）

| 阶段 | 工作项 | 状态 |
| --- | --- | --- |
| 1 | 纯 Go SQLite 驱动 modernc.org/sqlite v1.60.1 | 完成；Windows/Linux/macOS CI 通过 |
| 2 | Schema v2、统一事件表、分卷身份、统计触发器和 FTS5 | 完成；Schema 与旧库隔离测试通过 |
| 3 | 单写/有界只读连接池、4096 队列、100 条批量、150ms 刷新、失败状态统计 | 完成；并发、重试和关闭对账测试通过 |
| 4 | 事件游标查询、冷载荷按需读取、FTS 和只读分析 | 完成；查询边界测试通过 |
| 5 | gzip 归档、SHA-256 清单、WAL checkpoint 和恢复校验 | 完成；归档损坏及超限恢复测试通过 |
| 6 | Engine 的 TCP/UDP/HTTP/串口/VirtualCOM 事件接入新 Recorder | 已接入；协议与会话自动化测试通过，真实设备验收待做 |
| 7 | 50 MiB 自动切卷、跨卷会话连续性、候选卷恢复、重启恢复 | 自动切卷和 52 MiB 真实默认阈值回归通过；长时间、多卷连续压力测试待做 |
| 8 | 失败批次内存保留及 sidecar 持久化 | 部分完成；关闭/切卷失败时保存 sidecar，人工核对和恢复流程待验收；不自动重放提交结果不确定的批次 |
| 9 | ZIP 支持诊断包、元数据检查、脱敏和 GUI 导出入口 | 完成；诊断导出并发写入回归通过；独立 AI `.ai.json` 诊断查询未实现 |
| 10 | 五平台桌面包构建、完整性校验及 Recorder 持续吞吐 | 五平台构建和自动化校验通过；交互式 GUI 与真实串口验收待做；性能结果见第七节 |

说明：失败批次提交结果不确定时不能盲目自动重放。当前 sidecar 用于持久保留和诊断，自动恢复策略需要单独设计幂等导入与人工确认流程。

## 七、五平台构建与性能验收记录

- 已验收代码提交：`c550857a62651abb3d2170a4cc7ab1eccfb67006`。
- SQLite CI：[47603775159 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47603775159)。
- 五平台桌面包构建：[47603775142 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47603775142)。
- Windows Go tests、Linux Race/Vet、Go module graph、macOS desktop bridge 均通过。
- 新增 `TestEngineStoreAutoRotatesAtProduction50MiBThreshold`，使用 52 MiB 载荷验证默认生产阈值自动切卷；新增诊断导出期间并发写入测试，Linux Race 和 Windows 测试均通过。
- Recorder 基准使用 Go 1.26.0、Linux AMD64、10 秒、5 次，样本为 7,910 / 9,871 / 9,893 / 9,982 / 10,151 events/s；中位数 9,893、平均值 9,561 events/s。10,000 events/s 尚未稳定达标，不标记为通过。
- 五平台构建 Artifact ZIP 已下载检查；Windows 完整 ZIP 和 GUI ZIP 的 SHA-256 清单逐项匹配；Linux AMD64/ARM64 ELF 架构和 tar.gz 内容正确；macOS Intel 与 Apple Silicon DMG 的 UDIF `koly` trailer 校验通过。
- 详细 Artifact SHA-256、文件清单及尚未完成的现场验收见 [SQLite v1.6.0 发布验收记录](sqlite-v1.6.0-release-acceptance.md)。
- 当前构建为验收附件，不是 GitHub Release；未创建正式 Tag，未合并 main。Android 构建在本轮 push CI 中按条件跳过。

## 八、合并 main 的准入门槛

1. Engine 的生产收发路径继续保持只使用 v1.6 Recorder；确认旧版同步 `received_data` 路径不被新版 Engine 调用。
2. 串口、TCP/UDP、HTTP、VirtualCOM 的 TX/RX/SYS 事件具备稳定 session_uid、event_uid 和正确方向；补齐真实串口设备验收。
3. 新版数据库使用独立文件名和目录；启动不读取、不迁移、不覆盖旧库。
4. 50 MiB 自动切卷通过默认阈值回归、多会话跨卷、并发读写、候选卷创建失败、临时卷清理和重启恢复测试；补充长时间、多卷压力测试。
5. 明确失败批次 sidecar 的人工核对与恢复策略；在提交结果不确定时禁止盲目重放。
6. 自动归档、SHA-256、WAL checkpoint 和恢复流程通过故障注入测试。
7. ZIP 诊断包隐私边界、导出入口及导出期间并发写入通过自动化测试；如需 AI `.ai.json`，另立需求与验收。
8. Linux Race、Windows CI、Go vet、五平台包校验通过；补充 Windows/macOS GUI 实机冒烟和真实串口验收。
9. Recorder 当前五次中位数为 9,893 events/s；确认 10,000 events/s 是否为硬性发布门槛，如是则需稳定达标后再合并。

完成剩余准入门槛后再创建 PR 合并 main；合并不等于正式发布。正式 Tag 和 GitHub Release 必须单独验收，不提前发布。
