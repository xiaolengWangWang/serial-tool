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
