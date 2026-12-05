# CommBox SQLite 统一数据库 v1.6.0 实施记录

## 目标与边界

将 CommBox / VirtualCOM 本地采集记录系统升级到统一 SQLite v1.6.0。此版本号是数据库规范版本，不直接改变 CommBox 产品版本。

## 驱动与连接池

- 使用 `modernc.org/sqlite v1.60.1`，统一纯 Go 驱动，避免 CGO 与纯 Go 两套数据库行为。
- 写连接池固定为单连接；读连接池为只读、有界连接池（最多 4 个连接）。
- 使用 WAL、外键、busy_timeout、synchronous=NORMAL、query_only 和严格 PRAGMA 检查。
- 设置库与采集记录库分离。

## Schema 与迁移

- 采用 STRICT 表：`sessions`、`events`、`event_payloads`、`schema_migrations`。
- `sessions.session_uid` 为跨分卷稳定标识；每卷仍保留整数 ID 作为局部关联键。
- `events.rtt_us` 可空：NULL 表示未测量，0 表示实测为 0 µs。
- 原始报文 BLOB 单独存放在 `event_payloads`；事件列表查询不读取原始报文。
- FTS5 使用 external-content 索引，并通过 INSERT / UPDATE / DELETE 触发器维护。
- 提供 `v_events_readable`、`v_session_stats`、`v_recent_errors` 只读视图。
- 保留 `received_data` 兼容视图及写入触发器，支持旧分析逻辑和历史工具读取。
- 旧活动库先执行 WAL 检查点，再通过 `VACUUM INTO` 生成迁移快照；在快照上迁移、完整性检查和外键检查通过后才替换活动文件。迁移前数据库保留为 `.pre-v1.6-*.bak`。
- 启动时自动迁移当前活动卷；更早的历史卷保持只读，分析功能同时支持旧表结构。

## 异步写入

- 队列容量：4096 条。
- 批量事务：最多 100 条或 150 ms。
- `Enqueue` / `Record` 成功仅表示已进入内存队列，不代表已提交。
- 队列满返回 `ErrQueueFull`；关闭返回 `ErrClosed`；持久化故障返回 `ErrWriteFailed`。
- `Flush(ctx)` 等待已接收记录提交或报告故障。
- `WriteStats` 暴露 accepted、committed、rejected、uncommitted、outcome_unknown、队列水位及提交耗时。
- SQLITE_BUSY / SQLITE_LOCKED 有界退避重试；事务提交结果未知时不自动重放，避免重复写入。

## 分卷、WAL 与归档

- 活动卷按 50 MB 逻辑大小或日期切换，活动卷信息写入原子更新的 `serial-manifest.json`。
- 切换前先创建新卷并复制仍活动的会话，再更新清单；旧卷中的会话段在归档前结束。
- 检查点显式读取 busy、log、checkpointed；检查点受阻时保留旧库和 WAL，不压缩、不删除。
- GZIP 归档完成后进行完整解压和源库 SHA-256 一致性校验，并生成 `.sha256` 清单；验证成功后才删除源库文件。
- 默认保留最近 10 份归档；解压缓存最多 3 份，打开的归档不会被淘汰。

## 查询、快照与 AI 诊断

- 只读查询使用 3 秒超时；事件游标查询最多 200 条/页。
- FTS 搜索参数化执行，关键词最长 256 字节，最多返回 200 条。
- 原始负载按 event_id 按需读取，不随事件列表返回。
- 快照通过 `VACUUM INTO` 创建临时文件，执行 integrity_check 后原子发布。
- AI 诊断包为本地 `.ai.json`，默认隐藏设备目标地址和原始报文；只有显式选择选项后才包含敏感证据。最终 JSON 默认上限 256 KiB，绝不自动上传。

## 验收

CI 覆盖 Windows、macOS、Linux 的 `go test ./...` 和 `go vet ./...`；Linux 额外执行 race detector 和 CGO-disabled core tests。

本实施记录随功能分支持续更新；正式产品版本和 Release tag 应在全部 CI、Windows GUI、VirtualCOM 实机回归通过后单独确定。
