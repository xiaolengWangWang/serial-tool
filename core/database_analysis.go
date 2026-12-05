package core

import (
	"container/heap"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const analysisByteLimit int64 = 8 << 20
const analysisDetailLimit = 20
const analysisRecordLimit = 1_000_000

func analysisFilename(name string) bool {
	return filepath.Base(name) == name && !strings.ContainsAny(name, "/\\\x00") &&
		strings.HasPrefix(name, "serial-data-") && (strings.HasSuffix(name, ".sqlite3") || strings.HasSuffix(name, ".sqlite3.gz"))
}

// ListAnalysisDatabases lists regular capture files only, in filename order.
func ListAnalysisDatabases(dir string) ([]string, error) {
	files := make([]string, 0)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return files, fmt.Errorf("读取数据库目录失败：%w", err)
	}
	for _, entry := range entries {
		if !analysisFilename(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return files, fmt.Errorf("读取数据库文件信息失败：%w", err)
		}
		if info.Mode().IsRegular() {
			files = append(files, entry.Name())
		}
	}
	return files, nil
}

func openAnalysisDatabase(dir, filename string) (*sql.DB, func(), error) {
	if !analysisFilename(filename) {
		return nil, nil, fmt.Errorf("仅允许数据目录内的 serial-data-*.sqlite3 或 .sqlite3.gz 基础文件名")
	}
	path := filepath.Join(dir, filename)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, fmt.Errorf("数据库文件不可用：%w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("数据库必须是普通文件，不接受符号链接或目录")
	}
	release := func() {}
	if strings.HasSuffix(filename, ".sqlite3.gz") {
		path, release, err = acquireArchive(dir, filename)
		if err != nil {
			return nil, nil, err
		}
	}
	db, err := openSQLite(path, true, 1, 1)
	if err != nil {
		release()
		return nil, nil, err
	}
	return db, release, nil
}

func analysisTransport(mode string) string {
	mode = strings.ToUpper(strings.TrimSpace(mode))
	switch {
	case strings.HasPrefix(mode, "TCP"):
		return "TCP"
	case strings.HasPrefix(mode, "UDP"):
		return "UDP"
	case strings.Contains(mode, "串口"), strings.HasPrefix(mode, "SERIAL"):
		return "串口"
	default:
		return mode
	}
}

type analysisSource struct {
	name                                      string
	tx                                        *sql.Tx
	rows                                      *sql.Rows
	total, rxCount, txCount, rxBytes, txBytes int64
}

type analysisPacket struct {
	source                        *analysisSource
	id, size                      int64
	at, direction, mode, endpoint string
	order                         float64
}

// Only one head per file is kept while merging, never a million Go records.
type analysisQueue []analysisPacket

func (q analysisQueue) Len() int { return len(q) }
func (q analysisQueue) Less(i, j int) bool {
	if q[i].order != q[j].order {
		return q[i].order > q[j].order
	}
	if q[i].source.name != q[j].source.name {
		return q[i].source.name > q[j].source.name
	}
	return q[i].id > q[j].id
}
func (q analysisQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *analysisQueue) Push(x any)   { *q = append(*q, x.(analysisPacket)) }
func (q *analysisQueue) Pop() any     { old := *q; p := old[len(old)-1]; *q = old[:len(old)-1]; return p }

func (s *analysisSource) next() (analysisPacket, bool, error) {
	p := analysisPacket{source: s}
	if !s.rows.Next() {
		return p, false, s.rows.Err()
	}
	if err := s.rows.Scan(&p.id, &p.at, &p.direction, &p.mode, &p.endpoint, &p.size, &p.order); err != nil {
		return p, false, err
	}
	if p.size < 0 {
		return p, false, fmt.Errorf("记录 %d 的原始负载长度无效", p.id)
	}
	return p, true, nil
}

// analysisTimeout 是单次数据库分析的总时限;压力测试在 -race 下会放宽。
var analysisTimeout = 30 * time.Second

func AnalyzeDatabase(dir, filename, start, end, direction string, limit int) (string, error) {
	return AnalyzeDatabases(dir, []string{filename}, start, end, direction, limit)
}

// AnalyzeDatabases merges independently acquired read-only file snapshots.
// Bounds are inclusive RFC3339 instants; the newest-record limit is global.
// Run off the UI thread. No store is opened, migrated, or modified.
func AnalyzeDatabases(dir string, filenames []string, start, end, direction string, limit int) (string, error) {
	from, err := time.Parse(time.RFC3339Nano, start)
	if err != nil {
		return "", fmt.Errorf("开始时间必须为 RFC3339：%w", err)
	}
	to, err := time.Parse(time.RFC3339Nano, end)
	if err != nil {
		return "", fmt.Errorf("结束时间必须为 RFC3339：%w", err)
	}
	if from.After(to) {
		return "", fmt.Errorf("开始时间不能晚于结束时间")
	}
	if direction != "ALL" && direction != "RX" && direction != "TX" {
		return "", fmt.Errorf("方向必须为 ALL、RX 或 TX")
	}
	if limit < 1 || limit > analysisRecordLimit {
		return "", fmt.Errorf("记录上限必须在 1 至 %d 之间", analysisRecordLimit)
	}
	if len(filenames) == 0 {
		return "", fmt.Errorf("请至少选择一个数据库文件")
	}
	seen := make(map[string]bool)
	var names []string
	for _, name := range filenames {
		if !analysisFilename(name) {
			return "", fmt.Errorf("数据库文件名无效：%q", name)
		}
		if !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
	}
	sort.Strings(names)
	ctx, cancel := context.WithTimeout(context.Background(), analysisTimeout)
	defer cancel()
	const filter = ` FROM (SELECT *, CASE WHEN source IN ('发送','NET→SERIAL','SERIAL→NET') OR source GLOB '虚拟串口 #[0-9]* 发送'
        THEN 'TX' ELSE 'RX' END AS capture_direction FROM received_data) r JOIN sessions s ON s.id = r.session_id
		WHERE r.source <> '断开'
		AND julianday(r.received_at) BETWEEN julianday(?) AND julianday(?)
		AND (? = 'ALL' OR r.capture_direction = ?)`
	args := []any{from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano), direction, direction}
	var total, rxCount, txCount, rxBytes, txBytes int64
	var sources []*analysisSource
	queue := &analysisQueue{}
	for _, name := range names {
		db, release, err := openAnalysisDatabase(dir, name)
		if err != nil {
			return "", fmt.Errorf("数据库 %s：%w", name, err)
		}
		defer func() {
			_ = db.Close()
			release()
		}()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return "", fmt.Errorf("打开只读数据库 %s 失败：%w", name, err)
		}
		defer tx.Rollback()
		s := &analysisSource{name: name, tx: tx}
		schemaRows, schemaErr := tx.QueryContext(ctx, `SELECT raw_data FROM received_data LIMIT 0`)
		if schemaErr != nil {
			return "", fmt.Errorf("数据库 %s 缺少原始报文兼容字段：%w", name, schemaErr)
		}
		_ = schemaRows.Close()
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN r.capture_direction = 'RX' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN r.capture_direction = 'TX' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN r.capture_direction = 'RX' THEN r.size_bytes ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN r.capture_direction = 'TX' THEN r.size_bytes ELSE 0 END), 0)`+filter, args...).Scan(
			&s.total, &s.rxCount, &s.txCount, &s.rxBytes, &s.txBytes)
		if err != nil {
			return "", fmt.Errorf("统计数据库 %s 失败（请检查存储 schema）：%w", name, err)
		}
		total += s.total
		rxCount += s.rxCount
		txCount += s.txCount
		rxBytes += s.rxBytes
		txBytes += s.txBytes
		// Fetch lengths before BLOBs; each file contributes at most the global limit.
		s.rows, err = tx.QueryContext(ctx, `SELECT r.id, r.received_at, r.capture_direction, s.mode, s.endpoint, r.size_bytes, julianday(r.received_at)`+filter+
			` ORDER BY julianday(r.received_at) DESC, r.id DESC LIMIT ?`, append(args, limit)...)
		if err != nil {
			return "", fmt.Errorf("读取数据库 %s 失败：%w", name, err)
		}
		defer s.rows.Close()
		sources = append(sources, s)
		p, ok, err := s.next()
		if err != nil {
			return "", fmt.Errorf("读取数据库 %s 失败：%w", name, err)
		}
		if ok {
			heap.Push(queue, p)
		}
	}
	var selected [analysisDetailLimit]analysisPacket
	selectedCount := 0
	var rawBytes int64
	candidates := min(total, int64(limit))
	byteCapped := false
	for int64(selectedCount) < candidates && queue.Len() > 0 {
		p := heap.Pop(queue).(analysisPacket)
		if p.size > analysisByteLimit-rawBytes {
			byteCapped = true
			break
		}
		rawBytes += p.size
		selected[selectedCount%analysisDetailLimit] = p
		selectedCount++
		if int64(selectedCount) == candidates {
			break
		}
		next, ok, err := p.source.next()
		if err != nil {
			return "", fmt.Errorf("读取数据库 %s 失败：%w", p.source.name, err)
		}
		if ok {
			heap.Push(queue, next)
		}
	}
	for _, s := range sources {
		if err := s.rows.Close(); err != nil {
			return "", fmt.Errorf("关闭数据库 %s 查询失败：%w", s.name, err)
		}
	}
	if !byteCapped && int64(selectedCount) != candidates {
		return "", fmt.Errorf("数据库记录数量不一致，分析已取消")
	}
	details := min(selectedCount, analysisDetailLimit)
	var out strings.Builder
	fmt.Fprintf(&out, "本地 SQLite 数据分析\n数据库文件：%d 个\n时间范围（含边界）：%s 至 %s\n方向：%s\n", len(sources), start, end, direction)
	for _, s := range sources {
		fmt.Fprintf(&out, "文件：%s；筛选 %d 条；RX %d 条 / %d 字节；TX %d 条 / %d 字节\n", s.name, s.total, s.rxCount, s.rxBytes, s.txCount, s.txBytes)
	}
	fmt.Fprintf(&out, "筛选总计：%d 条；RX：%d 条 / %d 字节；TX：%d 条 / %d 字节\n", total, rxCount, rxBytes, txCount, txBytes)
	fmt.Fprintf(&out, "最新记录上限：%d 条（所有文件合计）；候选：%d 条；实际选中：%d 条；未选中：%d 条\n", limit, candidates, selectedCount, total-int64(selectedCount))
	fmt.Fprintf(&out, "原始负载上限：8 MiB（%d 字节）；选中负载：%d 字节；字节上限触发：%t\n", analysisByteLimit, rawBytes, byteCapped)
	fmt.Fprintf(&out, "因记录上限省略：%d 条；因字节上限省略：%d 条\n", total-candidates, candidates-int64(selectedCount))
	fmt.Fprintf(&out, "详细解析上限：%d 条；实际详细解析：%d 条；选中但未详细解析：%d 条（仅展开时间正序前 %d 条）\n", analysisDetailLimit, details, selectedCount-details, analysisDetailLimit)
	if total == 0 {
		out.WriteString("没有符合条件的报文。\n")
	}
	for i := selectedCount - 1; i >= selectedCount-details; i-- {
		p := selected[i%analysisDetailLimit]
		fmt.Fprintf(&out, "\n来源文件：%s\n记录 #%d | %s | %s | %s（连接 %s %s）| %d 字节\n", p.source.name, p.id, p.at, p.direction, analysisTransport(p.mode), p.mode, p.endpoint, p.size)
		var raw []byte
		if err := p.source.tx.QueryRowContext(ctx, `SELECT raw_data FROM received_data WHERE id = ?`, p.id).Scan(&raw); err != nil {
			return "", fmt.Errorf("读取数据库 %s 记录 %d 原始负载失败：%w", p.source.name, p.id, err)
		}
		if raw == nil || int64(len(raw)) != p.size {
			return "", fmt.Errorf("记录 %d 原始负载缺失或长度不一致", p.id)
		}
		// 输出原始 HEX，协议由 AI 据字节判定，不附带可能误导的派生解析（数据类型候选等）；
		// 大包仅预览前若干字节，避免报告膨胀。例外是 ModbusSummary：CRC 这类要精确计算的
		// 结论模型算不准，而它只在帧确实像 Modbus 时才给，不会把普通数据标成 Modbus。
		const hexPreview = 512
		if len(raw) > hexPreview {
			fmt.Fprintf(&out, "HEX（前 %d/%d 字节）：% X …\n", hexPreview, len(raw), raw[:hexPreview])
		} else {
			fmt.Fprintf(&out, "HEX：% X\n", raw)
		}
		if s := ModbusSummary(analysisTransport(p.mode), raw); s != "" {
			fmt.Fprintf(&out, "本地解析：%s\n", s)
		}
	}
	return out.String(), nil
}
