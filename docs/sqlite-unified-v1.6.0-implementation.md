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

目标阈值：50,000,000 字节。切卷流程必须先准备并验证新卷，再切换当前写入引用：

1. 当前批次提交完成后检测卷大小。
2. 创建新的独立事件数据库，写入新的 volume_id、序号和 previous_volume_id。
3. 初始化并验证 Schema、连接池和会话映射。
4. 原子切换活跃卷；旧卷停止接收新事件并封存。
5. 旧卷排空读者、完成 WAL checkpoint 后进入异步归档。
6. gzip 归档包含 SHA-256 清单；归档格式版本为 2，记录 store_uid、volume_id、卷序号和 Schema 版本。
7. 恢复前验证压缩文件哈希、解压文件哈希、文件大小、Schema、卷身份和 integrity_check。

检查点受阻或归档失败时保留源数据库和 WAL 文件组，不提前删除。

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
| 7 | 50 MB 自动切卷、跨卷会话连续性、候选卷恢复、重启恢复 | 已实现；切卷测试使用较小阈值加速，真实 50 MB 长时压测待做 |
| 8 | 失败批次内存保留及 sidecar 持久化 | 部分完成；关闭/切卷失败时保存 sidecar，启动后自动恢复/重放尚未实现 |
| 9 | ZIP 支持诊断包、元数据检查、脱敏和 GUI 导出入口 | 完成；独立的 AI .ai.json 诊断查询仍未实现 |
| 10 | 五平台桌面包构建、完整性校验及 Recorder 持续吞吐 | 完成；Linux AMD64 6-byte payload 基准达到 16,158 条/秒；GUI 实机和真实串口验收待做 |

说明：失败批次提交结果不确定时不能盲目自动重放。当前 sidecar 用于持久保留和诊断，自动恢复策略需要单独设计幂等导入与人工确认流程。

## 七、五平台构建与性能验收记录

- 验收代码提交：867df100ef829eff0ad353f8c29185e7ed5ecf89。
- SQLite CI： https://github.com/xiaolengWangWang/serial-tool/actions/runs/47598309790 — success。
- 五平台桌面包构建：https://github.com/xiaolengWangWang/serial-tool/actions/runs/47598309813 — success。
- Linux Recorder 持续写入基准：Go 1.26.0、Linux AMD64、Intel Xeon 6975P-C、5 秒、6-byte payload，提交 108,519 条，测得 16,158 events/s（61,888 ns/op、1,931 B/op、43 allocs/op）。
- 性能优化：每个批次复用 sessions/events/event_payloads 预编译 SQL statement；同一 CI Runner 优化前 8,359 events/s，优化后 16,158 events/s。
- Windows 交付：完整 ZIP 与 GUI ZIP 均生成；两个 ZIP 的 CRC 和内部 SHA256 清单逐文件校验通过。
- Linux 交付：AMD64、ARM64 ELF 类型、tar.gz 内容和 Artifact SHA256 校验通过；AMD64 二进制 --version 返回 0.11.10。
- macOS 交付：Intel 与 Apple Silicon DMG 均生成，外层 ZIP CRC、Artifact SHA256 和 UDIF koly 结束标记校验通过。
- Windows bsdtar 生成 7z 时会异常退出（-1073741819）；现已降级为可选格式，失败不阻断完整 ZIP/GUI ZIP。当前交付不依赖 7z。
- 当前构建为验收附件，不是 GitHub Release；未创建正式 Tag，未合并 main。Android 构建在本轮 push CI 中按条件跳过。

## 八、合并 main 的准入门槛

1. Engine 的生产收发路径继续保持只使用 v1.6 Recorder；确认旧版同步 `received_data` 路径不被新版 Engine 调用。
2. 串口、TCP/UDP、HTTP、VirtualCOM 的 TX/RX/SYS 事件具备稳定 session_uid、event_uid 和正确方向；补齐真实串口设备验收。
3. 新版数据库使用独立文件名和目录；启动不读取、不迁移、不覆盖旧库。
4. 50 MB 自动切卷通过多会话跨卷、并发读写、候选卷创建失败、清单发布中断和重启恢复测试；补充实际阈值压力测试。
5. 明确失败批次 sidecar 的恢复策略；在提交结果不确定时禁止盲目重放。
6. 自动归档、SHA-256、WAL checkpoint 和恢复流程通过故障注入测试。
7. ZIP 支持诊断包的隐私边界和导出入口通过自动化测试；如需 AI `.ai.json`，另立需求与验收。
8. Linux Race、Windows CI、Go vet、五平台包校验通过；补充 10,000 条/秒性能测试、Windows/macOS GUI 实机冒烟和真实串口验收。

完成剩余准入门槛后再创建 PR 合并 main；合并不等于正式发布。正式 Tag 和 GitHub Release 必须单独验收，不提前发布。
