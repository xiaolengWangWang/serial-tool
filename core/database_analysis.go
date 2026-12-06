package core

import (
	"container/heap"
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"serial-tool/core/recorder"
)

const analysisByteLimit int64 = 8 << 20
const analysisDetailLimit = 20
const analysisRecordLimit = 1_000_000

func analysisFilename(name string) bool {
	return filepath.Base(name) == name && !strings.ContainsAny(name, "/\\\x00") &&
		strings.HasPrefix(name, "commbox-volume-") && strings.HasSuffix(name, ".sqlite3")
}

// ListAnalysisDatabases lists only new-format v1.6 event volumes. Previous
// serial-data databases are intentionally not visible to the new analyzer.
func ListAnalysisDatabases(dir string) ([]string, error) {
	files := make([]string, 0)
	entries, err := os.ReadDir(dir)
	if err != nil { return files, fmt.Errorf("读取数据库目录失败：%w", err) }
	for _, entry := range entries {
		if !analysisFilename(entry.Name()) { continue }
		info, err := entry.Info()
		if err != nil { return files, fmt.Errorf("读取数据库文件信息失败：%w", err) }
		if info.Mode().IsRegular() { files = append(files, entry.Name()) }
	}
	sort.Strings(files)
	return files, nil
}

func openAnalysisDatabase(dir, filename string) (*sql.DB, error) {
	if !analysisFilename(filename) {
		return nil, fmt.Errorf("仅允许数据目录内的 commbox-volume-*.sqlite3 新格式分卷文件名")
	}
	path, err := filepath.Abs(filepath.Join(dir, filename))
	if err != nil { return nil, err }
	info, err := os.Lstat(path)
	if err != nil { return nil, fmt.Errorf("数据库文件不可用：%w", err) }
	if !info.Mode().IsRegular() { return nil, fmt.Errorf("数据库必须是普通文件，不接受符号链接或目录") }

	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "foreign_keys(1)")
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") { uriPath = "/" + uriPath }
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: uriPath, RawQuery: q.Encode()}).String())
	if err != nil { return nil, err }
	db.SetMaxOpenConns(1)
	pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil { db.Close(); return nil, fmt.Errorf("打开事件分卷失败：%w", err) }
	kind, version, err := recorder.DetectSchema(pingCtx, db)
	if err != nil { db.Close(); return nil, err }
	if kind != recorder.SchemaUnified || version != recorder.CurrentSchemaVersion {
		db.Close()
		return nil, fmt.Errorf("不支持的事件数据库格式：%s schema=%d，要求 schema=%d", kind, version, recorder.CurrentSchemaVersion)
	}
	if _, err := recorder.ReadVolumeMetadata(pingCtx, db); err != nil { db.Close(); return nil, err }
	return db, nil
}

func analysisTransport(mode string) string {
	mode = strings.ToUpper(strings.TrimSpace(mode))
	switch {
	case strings.HasPrefix(mode, "TCP"): return "TCP"
	case strings.HasPrefix(mode, "UDP"): return "UDP"
	case strings.Contains(mode, "串口"), strings.HasPrefix(mode, "SERIAL"): return "串口"
	default: return mode
	}
}

type analysisSource struct {
	name string
	tx *sql.Tx
	rows *sql.Rows
	total, rxCount, txCount, rxBytes, txBytes int64
}

type analysisPacket struct {
	source *analysisSource
	id, size, at int64
	direction, eventType, status, protocol, transport, endpoint, connectionID string
	summary, requestID, sessionUID string
}

type analysisQueue []analysisPacket

func (q analysisQueue) Len() int { return len(q) }
func (q analysisQueue) Less(i, j int) bool {
	if q[i].at != q[j].at { return q[i].at > q[j].at }
	if q[i].id != q[j].id { return q[i].id > q[j].id }
	return q[i].source.name > q[j].source.name
}
func (q analysisQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *analysisQueue) Push(x any) { *q = append(*q, x.(analysisPacket)) }
func (q *analysisQueue) Pop() any { old:=*q; p:=old[len(old)-1]; *q=old[:len(old)-1]; return p }

func (s *analysisSource) next() (analysisPacket, bool, error) {
	p := analysisPacket{source:s}
	if !s.rows.Next() { return p, false, s.rows.Err() }
	if err := s.rows.Scan(&p.id,&p.at,&p.direction,&p.eventType,&p.status,&p.protocol,&p.transport,
		&p.endpoint,&p.connectionID,&p.size,&p.summary,&p.requestID,&p.sessionUID); err != nil {
		return p,false,err
	}
	if p.size < 0 { return p,false,fmt.Errorf("事件 %d 的原始载荷长度无效",p.id) }
	return p,true,nil
}

var analysisTimeout = 30*time.Second

func AnalyzeDatabase(dir, filename, start, end, direction string, limit int) (string,error) {
	return AnalyzeDatabases(dir,[]string{filename},start,end,direction,limit)
}

// AnalyzeDatabases queries only the new event schema. It reads hot metadata first,
// then fetches BLOB payloads only for the bounded detail window.
func AnalyzeDatabases(dir string, filenames []string, start, end, direction string, limit int) (string,error) {
	from,err:=time.Parse(time.RFC3339Nano,start);if err!=nil{return "",fmt.Errorf("开始时间必须为 RFC3339：%w",err)}
	to,err:=time.Parse(time.RFC3339Nano,end);if err!=nil{return "",fmt.Errorf("结束时间必须为 RFC3339：%w",err)}
	if from.After(to){return "",fmt.Errorf("开始时间不能晚于结束时间")}
	if direction!="ALL"&&direction!="RX"&&direction!="TX"{return "",fmt.Errorf("方向必须为 ALL、RX 或 TX")}
	if limit<1||limit>analysisRecordLimit{return "",fmt.Errorf("记录上限必须在 1 至 %d 之间",analysisRecordLimit)}
	if len(filenames)==0{return "",fmt.Errorf("请至少选择一个数据库文件")}
	seen:=make(map[string]bool);names:=make([]string,0,len(filenames))
	for _,name:=range filenames{
		if !analysisFilename(name){return "",fmt.Errorf("数据库文件名无效：%q",name)}
		if !seen[name]{names=append(names,name);seen[name]=true}
	}
	sort.Strings(names)
	ctx,cancel:=context.WithTimeout(context.Background(),analysisTimeout);defer cancel()
	// An EngineStore directory uses the same lock as publication and commits.
	// Pin all selected snapshots before unlocking so the query sees one cut
	// across the volume chain. Exported files can still be analyzed offline.
	var snapshotLock *os.File
	if _, err := os.Stat(filepath.Join(dir, storeMutationLock)); err == nil {
		snapshotLock, err = lockStoreFile(ctx, dir, storeMutationLock)
		if err != nil {
			return "", err
		}
		defer func() {
			if snapshotLock != nil {
				_ = snapshotLock.Close()
			}
		}()
		paths, err := listUnifiedVolumeFiles(dir)
		if err != nil {
			return "", err
		}
		volumes := make([]unifiedVolumeFile, 0, len(paths))
		for _, path := range paths {
			volume, err := readUnifiedVolumeMetadata(ctx, path)
			if err != nil {
				return "", err
			}
			volumes = append(volumes, volume)
		}
		if err := validateUnifiedVolumeChain(volumes); err != nil {
			return "", err
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	fromMS,toMS:=from.UTC().UnixMilli(),to.UTC().UnixMilli()
	const filter=` FROM events e JOIN sessions s ON s.id=e.session_id
		WHERE e.created_at BETWEEN ? AND ? AND (?='ALL' OR e.direction=?)
	`
	args:=[]any{fromMS,toMS,direction,direction}
	var total,rxCount,txCount,rxBytes,txBytes int64
	var sources []*analysisSource
	queue:=&analysisQueue{}
	for _,name:=range names{
		db,err:=openAnalysisDatabase(dir,name);if err!=nil{return "",fmt.Errorf("数据库 %s：%w",name,err)}
		defer db.Close()
		tx,err:=db.BeginTx(ctx,&sql.TxOptions{ReadOnly:true});if err!=nil{return "",fmt.Errorf("打开分卷 %s 只读快照失败：%w",name,err)}
		defer tx.Rollback()
		if snapshotLock != nil {
			// SQLite pins its read view at the first read, not at BEGIN.
			var volumeID string
			if err := tx.QueryRowContext(ctx, "SELECT volume_id FROM volume_meta WHERE singleton=1").Scan(&volumeID); err != nil {
				return "", fmt.Errorf("固定分卷 %s 只读快照失败：%w", name, err)
			}
		}
		sources = append(sources, &analysisSource{name: name, tx: tx})
	}
	if snapshotLock != nil {
		if err := snapshotLock.Close(); err != nil {
			return "", err
		}
		snapshotLock = nil
	}
	for _, src := range sources {
		name, tx := src.name, src.tx
		err=tx.QueryRowContext(ctx,`SELECT COUNT(*),
			COALESCE(SUM(CASE WHEN e.direction='RX' THEN 1 ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN e.direction='TX' THEN 1 ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN e.direction='RX' THEN e.payload_len ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN e.direction='TX' THEN e.payload_len ELSE 0 END),0)`+filter,args...).Scan(
			&src.total,&src.rxCount,&src.txCount,&src.rxBytes,&src.txBytes)
		if err!=nil{return "",fmt.Errorf("统计事件分卷 %s 失败：%w",name,err)}
		total+=src.total;rxCount+=src.rxCount;txCount+=src.txCount;rxBytes+=src.rxBytes;txBytes+=src.txBytes
		src.rows,err=tx.QueryContext(ctx,`SELECT e.id,e.created_at,e.direction,e.event_type,e.status,s.protocol,
			COALESCE(NULLIF(e.transport,''),s.transport),e.endpoint,e.connection_id,e.payload_len,e.summary,
			COALESCE(e.request_id,''),s.session_uid`+filter+` ORDER BY e.created_at DESC,e.id DESC LIMIT ?`,append(args,limit)...)
		if err!=nil{return "",fmt.Errorf("读取事件分卷 %s 失败：%w",name,err)}
		p,ok,err:=src.next();if err!=nil{return "",fmt.Errorf("读取事件分卷 %s 失败：%w",name,err)}
		if ok{heap.Push(queue,p)}
	}
	var selected [analysisDetailLimit]analysisPacket
	selectedCount:=0
	var rawBytes int64
	candidates:=min(total,int64(limit))
	byteCapped:=false
	for int64(selectedCount)<candidates&&queue.Len()>0{
		p:=heap.Pop(queue).(analysisPacket)
		if p.size>analysisByteLimit-rawBytes{byteCapped=true;break}
		rawBytes+=p.size
		selected[selectedCount%analysisDetailLimit]=p
		selectedCount++
		if int64(selectedCount)==candidates{break}
		next,ok,err:=p.source.next();if err!=nil{return "",fmt.Errorf("读取事件分卷 %s 失败：%w",p.source.name,err)}
		if ok{heap.Push(queue,next)}
	}
	for _,src:=range sources{if err:=src.rows.Close();err!=nil{return "",fmt.Errorf("关闭分卷 %s 查询失败：%w",src.name,err)}}
	if !byteCapped&&int64(selectedCount)!=candidates{return "",fmt.Errorf("数据库记录数量不一致，分析已取消")}
	details:=min(selectedCount,analysisDetailLimit)
	var out strings.Builder
	fmt.Fprintf(&out,"CommBox SQLite v1.6 本地事件分析\n数据库分卷：%d 个\n时间范围（含边界）：%s 至 %s\n方向：%s\n",len(sources),start,end,direction)
	for _,src:=range sources{
		fmt.Fprintf(&out,"分卷：%s；筛选 %d 条；RX %d 条 / %d 字节；TX %d 条 / %d 字节\n",src.name,src.total,src.rxCount,src.rxBytes,src.txCount,src.txBytes)
	}
	fmt.Fprintf(&out,"筛选总计：%d 条；RX：%d 条 / %d 字节；TX：%d 条 / %d 字节\n",total,rxCount,rxBytes,txCount,txBytes)
	fmt.Fprintf(&out,"最新记录上限：%d 条（所有分卷合计）；候选：%d 条；实际选中：%d 条；未选中：%d 条\n",limit,candidates,selectedCount,total-int64(selectedCount))
	fmt.Fprintf(&out,"原始载荷上限：8 MiB（%d 字节）；选中载荷：%d 字节；字节上限触发：%t\n",analysisByteLimit,rawBytes,byteCapped)
	fmt.Fprintf(&out,"因记录上限省略：%d 条；因字节上限省略：%d 条\n",total-candidates,candidates-int64(selectedCount))
	fmt.Fprintf(&out,"详细解析上限：%d 条；实际详细解析：%d 条；选中但未详细解析：%d 条\n",analysisDetailLimit,details,selectedCount-details)
	if total==0{out.WriteString("没有符合条件的事件。\n")}
	for i:=selectedCount-1;i>=selectedCount-details;i--{
		p:=selected[i%analysisDetailLimit]
		fmt.Fprintf(&out,"\n来源分卷：%s\n事件 #%d | %s | %s | %s/%s | %s（连接 %s）| %d 字节\n",
			p.source.name,p.id,time.UnixMilli(p.at).UTC().Format(time.RFC3339Nano),p.direction,p.protocol,p.eventType,
			analysisTransport(p.transport),p.endpoint,p.size)
		var raw []byte
		if err:=p.source.tx.QueryRowContext(ctx,"SELECT raw_bytes FROM event_payloads WHERE event_id=?",p.id).Scan(&raw);err!=nil{
			return "",fmt.Errorf("读取分卷 %s 事件 %d 原始载荷失败：%w",p.source.name,p.id,err)
		}
		if int64(len(raw))!=p.size{return "",fmt.Errorf("事件 %d 原始载荷长度不一致",p.id)}
		const hexPreview=512
		if len(raw)>hexPreview{fmt.Fprintf(&out,"HEX（前 %d/%d 字节）：% X …\n",hexPreview,len(raw),raw[:hexPreview])}else{fmt.Fprintf(&out,"HEX：% X\n",raw)}
		if summary:=ModbusSummary(analysisTransport(p.transport),raw);summary!=""{fmt.Fprintf(&out,"本地解析：%s\n",summary)}
		if p.status!="SUCCESS"{fmt.Fprintf(&out,"状态：%s；摘要：%s\n",p.status,p.summary)}
		if p.requestID!=""{fmt.Fprintf(&out,"Request ID：%s\n",p.requestID)}
		fmt.Fprintf(&out,"Session UID：%s\n",p.sessionUID)
	}
	return out.String(),nil
}
