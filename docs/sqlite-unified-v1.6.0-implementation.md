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
| 2 | Schema v2、统一事件表、分卷身份、统计触发器和 FTS5 | 完成；旧库隔离和 Schema 边界测试通过 |
| 3 | 单写/有界只读连接池、4096 队列、100 条批量、150ms 刷新 | 完成；并发、重试、关闭排空和 Race 测试通过 |
| 4 | 事件游标查询、冷载荷按需读取、FTS 和只读分析 | 完成；GUI 支持多卷选择和时间范围分析 |
| 5 | gzip 归档、SHA-256 清单、WAL checkpoint 和归档恢复 | 完成；损坏、超限、完整性和分卷身份测试通过 |
| 6 | Engine 的 TCP/UDP/HTTP/串口/VirtualCOM 事件接入新 Recorder | 已接入；Windows 测试和 Linux Race 通过，真实设备验收待做 |
| 7 | 50 MiB 自动切卷、跨卷会话连续性、崩溃恢复 | 生产阈值 52 MiB 回归通过；13 卷/12 次连续切卷及跨卷查询压力测试通过 |
| 8 | 失败批次 sidecar 安全恢复 | 已实现全卷 event_uid 核对、内容比对、缺失事件补入、分批和幂等重试；跨卷及 205 条恢复测试通过 |
| 9 | ZIP 诊断包、脱敏、并发写入及 GUI 恢复入口 | 已实现；Windows/macOS GUI 编译通过，实机交互验收待做 |
| 10 | 五平台桌面包构建与 Recorder 性能验收 | 五平台构建及 ZIP/DMG 内容校验通过；性能在不同 Runner CPU 上存在明显差异，需进一步剖析 |

## 七、五平台构建与性能验收记录

### 自动化测试与构建

- 最新 SQLite CI：[47613602335 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47613602335)。
- 最新五平台构建：[47613602337 — success](https://github.com/xiaolengWangWang/serial-tool/actions/runs/47613602337)。
- macOS Race、Go Vet、Bridge 和 GUI layout smoke test：全部通过。
- Linux：`go test -race -count=1 -timeout=10m ./...` 与 `go vet ./...` 通过。
- Windows：`go test -count=1 -timeout=10m ./...` 通过。
- macOS：桌面 Bridge 编译通过。
- Windows、Linux AMD64/ARM64、macOS Intel/Apple Silicon 构建均通过。
- macOS Intel 和 Apple Silicon DMG 均完成挂载、App 主程序、Info.plist 版本、Applications 链接和代码签名检查。
- 13 卷/12 次连续切卷、跨卷查询、失败批次恢复、205 条分批恢复、重复执行幂等和 UID 并发唯一性测试通过。

### 批量写入优化

`InsertEventsBatch` 已改为：

- 一个多行 `INSERT INTO events ... RETURNING id,event_uid`。
- 一个多行 `INSERT INTO event_payloads`。
- 仍在同一事务中提交。
- 保留会话一致性校验、唯一约束、外键、统计触发器、FTS、WAL 和原有回滚语义。

最新 Intel Xeon 6975P Runner 的 SQLite 100 条批量写入吞吐为 37,814～38,188 events/s。该结果与不同型号 Runner 的旧基线不构成严格同机 A/B，但分层 Profile 显示逐条 SQL dispatch 已被明显减少。

### 事件 UID 优化

`newUnifiedEventUID` 现在每个进程启动时只读取一次 128 位随机起点，之后使用线程安全的 128 位递增序列；输出仍是原来的 32 位小写十六进制字符串。

- 16 个并发生产者共生成 16,384 个 UID，无重复。
- UID 格式和数据库字段长度保持不变。
- 三次 UID 微基准：36.04～36.71 ns/op，32 B/op，1 alloc/op。
- 避免每条事件都调用 `crypto/rand.Read`。

### Recorder 最新性能实测

最新复测 CI：EPYC 7763 Runner，Linux AMD64，Go 1.26.0，`-benchtime=10s -count=5`。另有 EPYC 9V74 和 Intel Xeon 6975P 复测。

| 测试 | 五次结果（events/s） | 中位数 |
| --- | --- | ---: |
| Recorder 端到端 | 21,936 / 22,397 / 22,372 / 22,349 / 22,377 | 22,372 |
| Recorder 入队 | 2,345,735 / 2,382,196 / 2,328,491 / 2,213,965 / 2,344,616 | 2,344,616 |
| SQLite 100 条批量写入 | 23,592 / 23,623 / 23,603 / 23,703 / 23,666 | 23,623 |

20 秒 CPU Profile 的端到端吞吐为 22,406 events/s。UID 微基准约 50.6～51.6 ns/op，32 B/op，1 alloc/op。

Intel Xeon 6975P Runner 的最新 CI Run 47612663938 结果：端到端五次样本 37,938 / 34,732 / 38,269 / 38,292 / 38,302 events/s，中位数 38,269；SQLite 100 条批量写入中位数 38,981 events/s；UID 微基准约 35.57 ns/op。两个不同 CPU 型号的最新优化后基准均超过 10,000 events/s。

### 优化前后对比与性能边界

| Runner CPU / 阶段 | Recorder 端到端中位数 |
| --- | ---: |
| EPYC 7763，逐条 SQL + 每事件随机 UID | 7,418 events/s |
| EPYC 7763，多行 SQL + 进程序列 UID | 22,372 events/s |
| Intel Xeon 6975P，多行 SQL + 进程序列 UID（Run 476117） | 36,736 events/s |
| Intel Xeon 6975P，多行 SQL + 进程序列 UID（Run 476126） | 38,269 events/s |
| Intel Xeon 6975P，多行 SQL + 进程序列 UID（Run 476136） | 37,497 events/s |

EPYC 7763 同型号 Runner 的最新结果约为旧基线的 3.0 倍。该比较来自不同 CI 执行实例，仍可能受到磁盘和宿主机负载影响，不作为严格同机 A/B 结论。

UID 优化后 Profile 的 Linux `Syscall6` 样本占比降至约 5.96%，此前约为 25%；SQLite VDBE 和 B-tree 写入仍是主要 CPU 热点。

**性能结论：** 最新优化后 CI 已在 EPYC 7763（22,372）、EPYC 9V74（24,743）和 Intel Xeon 6975P（37,497）三种 CPU 型号上稳定超过 10,000 events/s（各五次样本）。该指标可以作为当前 CI 验收结果，但仍需在实际部署硬件上复测；现场性能不能由 GitHub Runner 数据替代。不得通过降低同步级别或跳过持久化来换吞吐。

## 八、剩余正式发布准入门槛

1. Windows 和 macOS 实际桌面环境完成启动、数据库多卷分析、诊断 ZIP 导出、失败批次恢复和正常关闭实机冒烟测试。
2. 真实串口设备或硬件 loopback 完成 TX/RX 连续收发、断线重连及事件持久化验证。
3. 在生产 50 MiB 阈值下进行小时级持续运行、多会话、多卷现场压力测试；当前 13 卷自动化压力测试不替代现场长时间测试。
4. 使用真实失败批次 sidecar 完成人工恢复演练，核对已提交跳过、缺失事件补入、原始 sidecar 保留和恢复结果。
5. 在明确的参考硬件上完成 UID 优化后的重复性能测试，确认 10,000 events/s 是否为硬性发布门槛。
6. 完成独立代码审查；作者自检不能代替独立审查。
7. 上述准入项全部通过后，才将 PR #7 从 Draft 转为 Ready；审查后合并 main，再单独执行正式 Tag、五平台 Release 构建和安装包验收。

正式 GitHub Release、正式 Tag 和 main 合并目前均未执行。
