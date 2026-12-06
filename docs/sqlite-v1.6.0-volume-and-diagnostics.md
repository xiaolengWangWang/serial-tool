# SQLite v1.6.0 分卷与诊断包设计

## 1. 分卷策略

- 新数据库文件统一命名为 `commbox-volume-v2-000001.sqlite3`、`commbox-volume-v2-000002.sqlite3`。
- 默认分卷阈值为 50 MiB，后台每 500 ms 检查一次数据库文件及 WAL/SHM 文件总大小。
- 每个分卷有独立的 `volume_id`，同一存储使用稳定的 `store_uid`。
- 后续分卷通过 `previous_volume_id` 指向前一卷；序号必须连续。
- `session_uid` 在切卷前后保持不变，事件 ID 只在单卷内递增。
- 每卷的 `sessions` 统计字段（`event_count`、`tx_count`、`rx_count`、字节数和 RTT 统计）只累计本卷事件，不把上一卷的计数复制到新卷；会话全生命周期的统计需要沿分卷链按同一 `session_uid` 汇总。
- 50 MiB 是自动切卷触发阈值，不是单个事务或单个报文的硬上限；后台每 500 ms 检查一次，单次大批量写入可能使当前卷超过阈值后再触发切卷。

## 2. 切卷提交协议

1. 标记 EngineStore 正在切卷，阻止新事件进入旧 Recorder。
2. 排空已接受的事件队列；失败批次必须先保存 sidecar，无法保存时停止切卷并暂停写入。
3. 从旧卷读取完整会话快照。
4. 在 `.sqlite3.pending` 临时路径创建候选卷并恢复会话元数据。
5. 对候选卷执行 WAL TRUNCATE checkpoint，关闭数据库连接。
6. 将候选卷原子重命名为正式分卷文件。
7. 重新打开新卷并启动 Recorder。
8. 封存旧卷，切换 EngineStore 的活动数据库。
9. 将旧卷压缩为 gzip，并生成包含 SHA-256 的归档清单。

未完成发布的 `.pending` 文件不参与正式分卷链；启动恢复时会清理这些临时文件。只有正式文件名代表已发布分卷。

## 3. 崩溃恢复

- 只有旧活动卷：继续打开旧卷，并把进程退出时仍处于 OPEN 的会话标记为 INTERRUPTED。
- 旧卷与新活动卷同时存在：新卷已完成会话快照发布；启动时封存旧活动卷，再打开最新卷。
- 最新卷已封存：创建下一卷，恢复会话元数据；进程中断前仍为 OPEN 的会话标记为 INTERRUPTED。
- 检查分卷序号、Store UID 和 Previous Volume ID；发现链路断裂时拒绝静默拼接。
- 归档失败不删除源数据库，后台定期重试；归档异常通过诊断状态暴露。

## 4. 诊断包

Windows 和 macOS 分析中心提供“导出诊断包”。ZIP 包含：

- `manifest.json`：运行时、SQLite schema、活动分卷、Recorder 队列状态、错误状态。
- `volume-chain.json`：分卷身份、序号和链路校验结果。
- `integrity/*.json`：每卷 `PRAGMA integrity_check`、`foreign_key_check` 和会话计数。
- `failed-batches/index.json`：失败批次数量、方向和载荷字节数摘要。
- `archives/index.json`：gzip 归档清单和校验信息。
- `README.txt`：诊断包内容与隐私说明。

默认不打包原始通信载荷、设备目标地址、用户设置、AI 配置、密码、SQLite 数据库文件或 gzip 归档文件。失败批次 sidecar 仍单独保留在数据目录，不会被诊断包复制。

## 5. 验收要求

- Windows：Go 测试、Recorder/EngineStore 回归测试。
- Linux：`go test -race -count=1 -timeout=10m ./...`、`go vet ./...`、`go mod tidy -diff`。
- 自动切卷测试覆盖会话连续性、分卷链、失败切卷、临时卷清理和中断切卷恢复。
- 诊断包测试覆盖完整性报告、失败批次摘要、敏感数据排除和拒绝覆盖已有文件。

本文件描述 SQLite v1.6.0 实施分支的设计与验收要求，不代表已发布正式版本。


## 6. 失败批次 sidecar 恢复

失败批次恢复由操作者从数据库管理界面显式触发，不在应用启动时自动重放。

恢复前置条件与流程：

1. sidecar 必须位于当前 SQLite 数据目录根目录，文件名符合 `commbox-failed-batch-*.json`。
2. sidecar 的 Store UID 必须与当前数据库一致，来源 Volume ID 必须仍存在于分卷链。
3. 暂停新的 EngineStore 事件进入 Recorder，等待已接受事件排空。
4. 检查所有分卷的 Store UID、Volume ID、序号、Previous Volume ID 和 ACTIVE/SEALED 状态。
5. 对 sidecar 中每个 `event_uid` 扫描全部分卷；如果已存在，逐字段比较会话元数据、事件元数据和原始 BLOB。
6. 已存在且内容一致的事件跳过；不存在的事件才写入当前活动卷。
7. 写入按每批 100 条执行；中途退出后重新执行会先核对所有分卷，已提交事件会跳过。
8. 原始 sidecar 永不自动删除，保留供审计和后续调查。

拒绝恢复的情况：

- sidecar 属于其他 Store，或来源分卷不在当前链中。
- 分卷链断裂、数据库完整性检查失败或活动卷身份不一致。
- 同一个 event_uid 在多个分卷重复出现。
- 已存在 event_uid 的内容与 sidecar 不一致。
- 当前 Recorder 仍有未提交事件、处于失败状态或分卷切换异常。

该机制处理 COMMIT 返回错误、提交结果不确定的情况时，不会盲目重放：先在全卷链中查找 event_uid，已提交且内容一致则跳过；只有全卷链确认不存在的事件才会补入。恢复本身如果在提交时再次出现不确定结果，可安全重试并重新核对。

## 7. GUI 数据库管理

Windows 和 macOS 数据库管理入口提供：

- 分卷文件列表和多卷选择。
- 按时间范围、TX/RX 方向及结果条数执行只读跨卷分析。
- 按事件时间合并多卷记录，保持同一 Session UID 的连续查询。
- 导出脱敏 SQLite 诊断 ZIP；不包含原始通信 BLOB、数据库文件、密码或 AI 凭据。
- 选择失败批次 sidecar，二次确认后执行全卷 UID 核对和安全恢复。
- 显示已核对存在、实际补入数量及目标分卷；保留原始 sidecar。

跨卷分析会对用户选择的分卷执行只读查询，并按事件时间合并结果；单次分析受记录数和原始载荷字节上限约束，避免 GUI 一次加载过大的历史数据。

## 8. 当前自动化覆盖

- 生产 50 MiB 阈值下使用 52 MiB 载荷触发自动切卷。
- 12 次连续切卷形成 13 卷链，验证每卷会话 UID、单卷统计、归档清单及跨卷时间顺序查询。
- 失败批次恢复覆盖：已提交事件跳过、缺失事件补入、跨封存卷与活动卷核对、205 条事件分批恢复、重复执行幂等、跨 Store 拒绝和内容不一致拒绝。
- 诊断导出期间并发写入及关闭/导出串行化。
- gzip 归档 SHA-256、解压校验、SQLite integrity_check 和 schema/volume 身份核验。


## 9. Recorder 写入性能优化

### 多行 SQL 批量写入

每个 Recorder 批次最多 100 条事件，在同一个 SQLite 事务中执行：

1. 校验并确保涉及的 Session 元数据一致。
2. 多行 INSERT 写入 events，并通过 RETURNING 获取每条 event_uid 对应的 event_id。
3. 多行 INSERT 写入 event_payloads。
4. 提交同一个事务。

原有唯一约束、外键、统计触发器、FTS、WAL、事务回滚和提交结果不确定处理均保留。

### 事件 UID

- 每个进程启动时生成一次 128 位随机起点。
- 后续通过线程安全的 128 位递增序列生成 UID。
- 对外仍为 32 位小写十六进制字符串。
- 同一进程内保证不重复；不同进程使用独立随机起点，碰撞概率极低。
- 不再为每条事件单独调用操作系统随机数接口。

最新 CI 的 UID 微基准约 36 ns/op，16 个并发生产者的 16,384 个 UID 唯一性测试通过。

### 性能验收边界

性能基准必须记录 CPU 型号、Go 版本、操作系统、批次大小和样本次数。不同 Runner 型号的绝对吞吐不能直接视为代码回归或提升；发布性能门槛应绑定明确的参考硬件。不得降低同步级别、事务原子性或数据持久性来换取吞吐。


## 10. 诊断包与恢复文件边界

三类文件用途不同，不得混用：

| 文件 | 用途 | 是否可恢复数据库 |
| --- | --- | --- |
| 脱敏诊断 ZIP | 排查运行状态、分卷链、完整性、Recorder 失败摘要 | 否；不包含数据库文件和原始报文 BLOB |
| 分卷归档 `.sqlite3.gz` + manifest | 恢复完整的历史 SQLite 分卷 | 是；通过 `RestoreSQLiteArchive` 校验摘要、完整性和分卷身份后恢复 |
| 失败批次 `commbox-failed-batch-*.json` | 补回未成功持久化的事件 | 仅补入缺失事件；必须先核对当前 Store 的全部分卷 |

诊断 ZIP 仅供分析和传递，不应被当作数据库备份。数据库恢复使用 gzip 分卷归档；Recorder 失败事件恢复使用 sidecar 的全卷 UID reconciliation 流程。
