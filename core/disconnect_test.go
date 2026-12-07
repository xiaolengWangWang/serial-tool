package core

import (
	"database/sql"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestClassifyDisconnect(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		manual bool
		side   DisconnectSide
		detail string
	}{
		{"手动断开优先于错误", io.EOF, true, SideLocal, "本端调用了断开"},
		{"本端关闭连接", &net.OpError{Err: net.ErrClosed}, false, SideLocal, "本端已关闭连接"},
		{"对端正常关闭", io.EOF, false, SideRemote, "收到 FIN"},
		{"对端重置(Windows)", &net.OpError{Err: wsaeConnReset}, false, SideRemote, "连接被重置"},
		{"对端重置(Unix)", &net.OpError{Err: syscall.ECONNRESET}, false, SideRemote, "连接被重置"},
		{"本机中止", &net.OpError{Err: wsaeConnAborted}, false, SideLink, "网络栈中止"},
		{"读取超时", os.ErrDeadlineExceeded, false, SideLink, "读取超时"},
		{"没有错误", nil, false, SideUnknown, "没有错误"},
		{"不认识的错误", errors.New("boom"), false, SideUnknown, "未识别"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := classifyDisconnect(c.err, c.manual)
			if got.Side != c.side {
				t.Errorf("Side = %d, 期望 %d", got.Side, c.side)
			}
			if !strings.Contains(got.Detail, c.detail) {
				t.Errorf("Detail = %q, 期望包含 %q", got.Detail, c.detail)
			}
		})
	}
}

// 断开来源必须说成具体角色:我们拨出去的连接,断的是服务端;
// 我们接进来的连接,断的是客户端。
func TestDisconnectWhoNamesTheRole(t *testing.T) {
	remote := classifyDisconnect(io.EOF, false)
	if got := remote.Who(false); got != "服务端断开" {
		t.Errorf("出向连接对端断开 = %q", got)
	}
	if got := remote.Who(true); got != "客户端断开" {
		t.Errorf("入向连接对端断开 = %q", got)
	}
	local := classifyDisconnect(nil, true)
	if got := local.Who(false); got != "本端(客户端)主动断开" {
		t.Errorf("出向连接本端断开 = %q", got)
	}
	if got := local.Who(true); got != "本端(服务端)主动断开" {
		t.Errorf("入向连接本端断开 = %q", got)
	}
}

func TestDisconnectLineCarriesDetail(t *testing.T) {
	line := disconnectLine("TCP 连接已断开", "10.0.0.5:502", false, 83*time.Second,
		disconnectStats{RXBytes: 2048, TXBytes: 100, RXCount: 3, TXCount: 5},
		classifyDisconnect(io.EOF, false))
	for _, want := range []string{"服务端断开", "收到 FIN", "服务端 10.0.0.5:502", "00:01:23", "收 2.0 KB/3 帧", "发 100 B/5 帧", "底层错误 EOF"} {
		if !strings.Contains(line, want) {
			t.Errorf("日志缺少 %q:\n%s", want, line)
		}
	}
}

func TestSerialDisconnectLine(t *testing.T) {
	pulled := serialDisconnectLine("COM7", 5*time.Second, 64, 16, classifySerialDisconnect(errors.New("The device does not exist."), false))
	if !strings.Contains(pulled, "串口已断开:串口设备断开") || !strings.Contains(pulled, "端口 COM7") {
		t.Errorf("设备断开日志不对: %s", pulled)
	}
	// 串口没有对端进程,不能把设备掉线说成"服务端断开"。
	if strings.Contains(pulled, "服务端") || strings.Contains(pulled, "客户端") {
		t.Errorf("串口日志不应出现客户端/服务端角色: %s", pulled)
	}
	manual := serialDisconnectLine("COM7", time.Second, 0, 0, classifySerialDisconnect(nil, true))
	if !strings.Contains(manual, "本端主动断开") {
		t.Errorf("手动断开日志不对: %s", manual)
	}
}

type logSink struct {
	mu    sync.Mutex
	lines []string
}

func (l *logSink) add(line string) {
	l.mu.Lock()
	l.lines = append(l.lines, line)
	l.mu.Unlock()
}

// wait 等到出现包含 want 的日志,返回整行。
func (l *logSink) wait(t *testing.T, want string) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		for _, line := range l.lines {
			if strings.Contains(line, want) {
				l.mu.Unlock()
				return line
			}
		}
		l.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	t.Fatalf("没有等到包含 %q 的日志,实际日志:\n%s", want, strings.Join(l.lines, "\n"))
	return ""
}

func TestServerCloseIsReportedAsServerSide(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			close(accepted)
			return
		}
		accepted <- conn
	}()

	sink := &logSink{}
	engine, err := New(t.TempDir(), nil, sink.add)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	var eventPackets atomic.Int32
	engine.SetOnPacket(func(packet Packet) {
		if packet.Direction == "EVENT" {
			eventPackets.Add(1)
		}
	})
	if err := engine.Connect(Config{Mode: ModeTCPClient, Address: listener.Addr().String(), Baud: 115200, DataBits: 8, StopBits: 1}); err != nil {
		t.Fatal(err)
	}
	conn, ok := <-accepted
	if !ok {
		t.Fatal("服务端没有接受连接")
	}
	_ = conn.Close() // 服务端主动关闭

	line := sink.wait(t, "TCP 连接已断开")
	if !strings.Contains(line, "服务端断开") {
		t.Errorf("服务端关闭应报告为服务端断开: %s", line)
	}
	if strings.Contains(line, "本端") {
		t.Errorf("服务端关闭不应报告为本端断开: %s", line)
	}
	if got := eventPackets.Load(); got != 0 {
		t.Errorf("持久化断开事件不应伪装成收发报文回调, got %d", got)
	}
}

func TestClientCloseIsReportedAsClientSide(t *testing.T) {
	sink := &logSink{}
	engine, err := New(t.TempDir(), nil, sink.add)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	if err := engine.Connect(Config{Mode: ModeTCPServer, Address: "127.0.0.1:0", Baud: 115200, DataBits: 8, StopBits: 1}); err != nil {
		t.Fatal(err)
	}
	addr := engine.Stats().Endpoint
	if addr == "" {
		t.Fatal("服务端没有监听地址")
	}
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	sink.wait(t, "TCP 客户端已连接")
	_ = conn.Close() // 客户端主动关闭

	line := sink.wait(t, "TCP 连接已断开")
	if !strings.Contains(line, "客户端断开") {
		t.Errorf("客户端关闭应报告为客户端断开: %s", line)
	}
}

func TestManualDisconnectIsReportedAsLocal(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		<-time.After(3 * time.Second)
		_ = conn.Close()
	}()

	sink := &logSink{}
	engine, err := New(t.TempDir(), nil, sink.add)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	if err := engine.Connect(Config{Mode: ModeTCPClient, Address: listener.Addr().String(), Baud: 115200, DataBits: 8, StopBits: 1}); err != nil {
		t.Fatal(err)
	}
	sessionUID := engine.store.CurrentSessionUID()
	engine.Disconnect()

	line := sink.wait(t, "连接已断开")
	if !strings.Contains(line, "本端(客户端)主动断开") {
		t.Errorf("手动断开应报告为本端断开: %s", line)
	}
	waitEngineRecorderIdle(t, engine)
	db, err := sql.Open("sqlite", engine.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var direction, eventType, status string
	var payload []byte
	err = db.QueryRow(`SELECT e.direction,e.event_type,e.status,p.raw_bytes
		FROM events e
		JOIN sessions s ON s.id=e.session_id
		JOIN event_payloads p ON p.event_id=e.id
		WHERE s.session_uid=? AND e.event_type='DISCONNECT'
		ORDER BY e.id DESC LIMIT 1`, sessionUID).Scan(&direction, &eventType, &status, &payload)
	if err != nil {
		t.Fatalf("manual disconnect event was not persisted for session %s: %v", sessionUID, err)
	}
	if direction != "SYS" || eventType != "DISCONNECT" || status != "INFO" ||
		!strings.Contains(string(payload), "用户在本程序上断开") {
		t.Fatalf("manual disconnect event = direction %s, type %s, status %s, payload %q",
			direction, eventType, status, payload)
	}
}

func TestStaleTCPDisconnectEventCannotEnterReplacementSession(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	engine, err := New(t.TempDir(), nil, func(line string) {
		if strings.Contains(line, "TCP 连接已断开") {
			once.Do(func() { close(entered); <-release })
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	closedCallbacks := make(chan struct{}, 1)
	engine.SetOnClosed(func(epoch uint64) {
		if engine.IsCurrentDisconnectedEpoch(epoch) {
			engine.Disconnect()
		}
		closedCallbacks <- struct{}{}
	})
	if err := engine.Connect(Config{Mode: ModeTCPClient, Address: listener.Addr().String()}); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("disconnect callback not reached")
	}
	if err := engine.Connect(Config{Mode: ModeTCPClient, Address: listener.Addr().String()}); err != nil {
		t.Fatal(err)
	}
	replacementSession := engine.store.CurrentSessionUID()
	close(release)
	select {
	case <-closedCallbacks:
		t.Fatal("stale passive-close callback ran against the replacement session")
	case <-time.After(200 * time.Millisecond):
	}
	if got := engine.Stats().State; got != StateConnected {
		t.Fatalf("replacement connection state = %v, want StateConnected", got)
	}
	assertNoDisconnectEvent(t, engine, replacementSession)
	assertSessionRemainsOpen(t, engine, replacementSession)
}

func assertNoDisconnectEvent(t *testing.T, engine *Engine, sessionUID string) {
	t.Helper()
	waitEngineRecorderIdle(t, engine)
	db, err := sql.Open("sqlite", engine.store.Path())
	if err != nil { t.Fatal(err) }
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM events e JOIN sessions s ON s.id=e.session_id
		WHERE e.event_type='DISCONNECT' AND s.session_uid=?`, sessionUID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("stale disconnect event recorded in replacement session: %d", count)
	}
}

// 服务端没有任何客户端连进来时手动断开,本端也应算服务端,不能按"没有入向连接"当成客户端。
func TestManualDisconnectOfIdleServerIsReportedAsServer(t *testing.T) {
	for _, mode := range []Mode{ModeTCPServer, ModeUDPServer} {
		t.Run(string(mode), func(t *testing.T) {
			sink := &logSink{}
			engine, err := New(t.TempDir(), nil, sink.add)
			if err != nil {
				t.Fatal(err)
			}
			defer engine.Close()
			if err := engine.Connect(Config{Mode: mode, Address: "127.0.0.1:0", Baud: 115200, DataBits: 8, StopBits: 1}); err != nil {
				t.Fatal(err)
			}
			engine.Disconnect()

			line := sink.wait(t, "连接已断开")
			if !strings.Contains(line, "本端(服务端)主动断开") {
				t.Errorf("空闲服务端手动断开应报告为本端(服务端): %s", line)
			}
		})
	}
}

// 两端 UI 收到 onClosed 都会调 Disconnect 收尾;对端关闭后不能再补一条"用户在本程序上断开"。
func TestPassiveCloseThenUIDisconnectIsNotReportedAsUser(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	sink := &logSink{}
	engine, err := New(t.TempDir(), nil, sink.add)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	closed := make(chan struct{})
	engine.SetOnClosed(func(epoch uint64) {
		if engine.IsCurrentDisconnectedEpoch(epoch) {
			engine.Disconnect()
		}
		close(closed)
	})
	if err := engine.Connect(Config{Mode: ModeTCPClient, Address: listener.Addr().String()}); err != nil {
		t.Fatal(err)
	}
	sessionUID := engine.store.CurrentSessionUID()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("onClosed not called")
	}
	sink.wait(t, "服务端断开")
	waitEngineRecorderIdle(t, engine)
	db, err := sql.Open("sqlite", engine.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var endedAt sql.NullInt64
	if err := db.QueryRow("SELECT ended_at FROM sessions WHERE session_uid=?", sessionUID).Scan(&endedAt); err != nil {
		t.Fatal(err)
	}
	if !endedAt.Valid || endedAt.Int64 <= 0 {
		t.Fatalf("passive close left session %s OPEN: ended_at=%v", sessionUID, endedAt)
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	for _, line := range sink.lines {
		if strings.Contains(line, "用户在本程序上断开") {
			t.Errorf("对端关闭后误报用户断开: %s", line)
		}
	}
}

// 断开汇总写的是"本次连接"的收发量,不能带上之前连接的累计值。
func TestDisconnectSummaryCountsOnlyThisSession(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(io.Discard, conn) }()
		}
	}()
	sink := &logSink{}
	engine, err := New(t.TempDir(), nil, sink.add)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	for round := 1; round <= 2; round++ {
		if err := engine.Connect(Config{Mode: ModeTCPClient, Address: listener.Addr().String()}); err != nil {
			t.Fatal(err)
		}
		if round == 1 {
			if err := engine.Send(strings.Repeat("A", 1000), false, ""); err != nil {
				t.Fatal(err)
			}
		}
		engine.Disconnect()
	}
	var summaries []string
	sink.mu.Lock()
	for _, line := range sink.lines {
		if strings.HasPrefix(line, "连接已断开") {
			summaries = append(summaries, line)
		}
	}
	sink.mu.Unlock()
	if len(summaries) != 2 {
		t.Fatalf("summaries = %q", summaries)
	}
	if !strings.Contains(summaries[0], "发 1000 B/1 帧") {
		t.Errorf("第一次连接应发 1000 B: %s", summaries[0])
	}
	if !strings.Contains(summaries[1], "发 0 B/0 帧") {
		t.Errorf("第二次连接没有发送,不应带上上次的收发: %s", summaries[1])
	}
}

func TestDisconnectEndsSessionWhenAlreadyDisconnected(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	engine, err := New(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	if err := engine.Connect(Config{Mode: ModeTCPClient, Address: listener.Addr().String()}); err != nil {
		t.Fatal(err)
	}
	sessionUID := engine.store.CurrentSessionUID()
	if sessionUID == "" {
		t.Fatal("Connect did not create a session UID")
	}

	// A passive read-loop close marks the state disconnected before the UI
	// calls Disconnect to perform the remaining cleanup.
	atomic.StoreInt32(&engine.state, int32(StateDisconnected))
	engine.Disconnect()
	waitEngineRecorderIdle(t, engine)

	db, err := sql.Open("sqlite", engine.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var endedAt sql.NullInt64
	if err := db.QueryRow("SELECT ended_at FROM sessions WHERE session_uid=?", sessionUID).Scan(&endedAt); err != nil {
		t.Fatal(err)
	}
	if !endedAt.Valid || endedAt.Int64 <= 0 {
		t.Fatalf("session %s remained OPEN after Disconnect from StateDisconnected: ended_at=%v", sessionUID, endedAt)
	}
}

func assertSessionRemainsOpen(t *testing.T, engine *Engine, sessionUID string) {
	t.Helper()
	waitEngineRecorderIdle(t, engine)
	db, err := sql.Open("sqlite", engine.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var endedAt sql.NullInt64
	if err := db.QueryRow("SELECT ended_at FROM sessions WHERE session_uid=?", sessionUID).Scan(&endedAt); err != nil {
		t.Fatal(err)
	}
	if endedAt.Valid {
		t.Fatalf("replacement session %s was unexpectedly closed at %d", sessionUID, endedAt.Int64)
	}
}
