package core

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	neturl "net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.bug.st/serial"
)

type Mode string

const (
	ModeSerial       Mode = "串口"
	ModeTCPServer    Mode = "TCP 服务端"
	ModeTCPClient    Mode = "TCP 客户端"
	ModeUDPServer    Mode = "UDP 服务端"
	ModeUDPClient    Mode = "UDP 客户端"
	ModeSerialServer Mode = "串口服务器"
	ModeHTTPClient   Mode = "HTTP 客户端"
)

// tcpDialTimeout 限制 TCP 客户端首次连接。目标不通(丢包不回 RST)时系统默认
// 要等 75 秒左右(macOS 实测)才报超时,界面一直停在"正在连接"。
const tcpDialTimeout = 10 * time.Second

type Config struct {
	Mode              Mode
	SerialName        string
	Baud              int
	DataBits          int
	StopBits          int
	Parity            string
	Protocol          string
	Role              string
	Address           string
	AutoReconnect     bool
	ReconnectInterval time.Duration
}

type Engine struct {
	sync.Mutex
	port              io.ReadWriteCloser
	serialNote        string
	listener          net.Listener
	clients           map[net.Conn]*trackedConnection
	udp               *net.UDPConn
	udpPeer           *net.UDPAddr
	udpPeers          map[string]*udpPeerState
	udpDialed         bool
	bridge            bool
	bridgeReplyLatest bool
	latestConnection  string
	maxConnections    int
	serialEndpoint    string
	serialWrite       sync.Mutex
	networkWrite      sync.Mutex
	store             *EngineStore
	onData            func(string, []byte)
	onPacket          func(Packet)
	onLog             func(string)
	onClosed          func(uint64)
	mode              Mode
	httpURL           string
	httpClient        *http.Client
	vbridges          map[int]*vBridge // 后台运行的多个虚拟串口桥接
	vseq              int
	rxBytes           uint64
	txBytes           uint64
	rxCount           uint64
	txCount           uint64
	reconnects        uint64
	errCount          uint64
	state             int32
	startedAt         int64
	reconnectAddr     string
	reconnectStop     chan struct{}
	reconnectInterval time.Duration
	epoch             uint64
	idPrefix          string
	idSeq             uint64
	serialRXBytes     uint64
	serialTXBytes     uint64
	networkRXBytes    uint64
	networkTXBytes    uint64
	histMu            sync.Mutex
	favorites         map[string]string
	sendHistory       []string
	// sessionBase 是本次 Connect 时各计数的值。状态栏按 README 显示本次应用运行
	// 累计,断开汇总写的却是"本次连接"的时长与收发,须减去这个基线。
	sessionBase trafficCounters
}

type trafficCounters struct {
	rxBytes, txBytes, rxCount, txCount, serialRX, serialTX uint64
}

func (e *Engine) loadTraffic() trafficCounters {
	return trafficCounters{
		rxBytes:  atomic.LoadUint64(&e.rxBytes),
		txBytes:  atomic.LoadUint64(&e.txBytes),
		rxCount:  atomic.LoadUint64(&e.rxCount),
		txCount:  atomic.LoadUint64(&e.txCount),
		serialRX: atomic.LoadUint64(&e.serialRXBytes),
		serialTX: atomic.LoadUint64(&e.serialTXBytes),
	}
}

// sessionTrafficLocked 返回本次连接以来的收发量,调用方须持有 e.Lock。
func (e *Engine) sessionTrafficLocked() trafficCounters {
	now, base := e.loadTraffic(), e.sessionBase
	return trafficCounters{
		rxBytes:  now.rxBytes - base.rxBytes,
		txBytes:  now.txBytes - base.txBytes,
		rxCount:  now.rxCount - base.rxCount,
		txCount:  now.txCount - base.txCount,
		serialRX: now.serialRX - base.serialRX,
		serialTX: now.serialTX - base.serialTX,
	}
}

// SetOnClosed 注册"连接被动断开"回调(远端关闭、串口拔出、监听出错等,
// 不含用户主动 Disconnect)。用于让 UI 同步回未连接状态。
func (e *Engine) SetOnClosed(fn func(uint64)) {
	e.Lock()
	e.onClosed = fn
	e.Unlock()
}

// IsCurrentDisconnectedEpoch prevents a delayed UI callback from disconnecting a
// replacement connection after the original session has already been closed.
func (e *Engine) IsCurrentDisconnectedEpoch(epoch uint64) bool {
	e.Lock()
	defer e.Unlock()
	return e.epoch == epoch && ConnState(atomic.LoadInt32(&e.state)) == StateDisconnected
}

// recordPassiveDisconnectEvent atomically records the passive-close event and
// marks the same epoch disconnected before another Connect can rotate the session.
func (e *Engine) recordPassiveDisconnectEvent(epoch uint64, message string) bool {
	packet := e.newPacket("EVENT", "", "", "", "断开", "", []byte(message))
	packet.epoch = epoch
	packet.SessionKey = fmt.Sprintf("%s-%d", e.idPrefix, epoch)

	e.Lock()
	if e.epoch != epoch {
		e.Unlock()
		return false
	}
	atomic.StoreInt32(&e.state, int32(StateDisconnected))
	err := e.store.Record(packet)
	e.Unlock()
	if err != nil {
		e.emitLog("SQLite 事件写入失败: " + err.Error())
	}
	if err := e.store.EndSessionUID(packet.SessionKey); err != nil {
		e.emitLog("SQLite 会话关闭失败: " + err.Error())
	}
	return true
}

func (e *Engine) notifyClosed(epoch uint64) {
	e.Lock()
	if e.epoch != epoch || ConnState(atomic.LoadInt32(&e.state)) != StateDisconnected {
		e.Unlock()
		return
	}
	fn := e.onClosed
	e.Unlock()
	if fn != nil {
		fn(epoch)
	}
}

// recordEvent 把断开等事件报文持久化到数据库(source=断开),
// 此时会话尚未结束,写入的记录归属当前会话。
func (e *Engine) recordEventForSession(sessionKey, message string) {
	packet := e.newPacket("EVENT", "", "", "", "断开", "", []byte(message))
	// Disconnect increments the connection epoch before shutting down sockets.
	// Keep the event attached to the session that is actually being closed.
	packet.SessionKey = sessionKey
	if err := e.store.Record(packet); err != nil {
		e.emitLog("SQLite 事件写入失败: " + err.Error())
	}
}

func (e *Engine) recordEventAt(epoch uint64, message string) {
	packet := e.newPacket("EVENT", "", "", "", "断开", "", []byte(message))
	packet.epoch = epoch
	packet.SessionKey = fmt.Sprintf("%s-%d", e.idPrefix, epoch)
	// Hold Engine's lock through the storage write so session rotation cannot
	// move this event between the epoch check and Store.Record. Event rows remain
	// storage-only and do not enter the receive/send packet callback.
	e.Lock()
	if e.epoch != epoch {
		e.Unlock()
		return
	}
	err := e.store.Record(packet)
	e.Unlock()
	if err != nil {
		e.emitLog("SQLite 事件写入失败: " + err.Error())
	}
}

// storeSent 把一条成功发送的报文入库(source=发送),一条报文一条记录。
func (e *Engine) storeSent(data []byte) {
	e.Lock()
	mode := e.mode
	var transport, connectionID, endpoint, leg string
	switch mode {
	case ModeSerial, ModeSerialServer:
		transport, leg, endpoint = "SERIAL", "serial", e.serialEndpoint
	case ModeTCPClient, ModeTCPServer:
		transport, leg = "TCP", "network"
		if len(e.clients) == 1 {
			for _, c := range e.clients {
				connectionID, endpoint = c.id, c.conn.RemoteAddr().String()
			}
		}
	case ModeUDPClient, ModeUDPServer:
		transport, leg = "UDP", "network"
		if e.udpPeer != nil {
			endpoint = e.udpPeer.String()
			if peer := e.udpPeers[endpoint]; peer != nil {
				connectionID = peer.id
			}
		}
	}
	e.Unlock()
	if transport == "TCP" {
		atomic.AddUint64(&e.txCount, 1)
		atomic.AddUint64(&e.txBytes, uint64(len(data)))
		return
	}
	e.storeSentPacket(e.newPacket("TX", transport, connectionID, endpoint, "发送", leg, data))
}

func (e *Engine) storeSentPacket(packet Packet) {
	atomic.AddUint64(&e.txCount, 1)
	atomic.AddUint64(&e.txBytes, uint64(len(packet.Data)))
	if err := e.emitPacket(packet); err != nil {
		e.emitLog("SQLite 发送记录写入失败: " + err.Error())
	}
}

func New(dataDir string, onData func(string, []byte), onLog func(string)) (*Engine, error) {
	store, err := OpenEngineStore(dataDir)
	if err != nil {
		return nil, err
	}
	e := &Engine{store: store, onData: onData, onLog: onLog, vbridges: map[int]*vBridge{}, favorites: map[string]string{}, idPrefix: randomIDPrefix()}
	e.LoadFavorites()
	return e, nil
}

// LocalIP 返回本机对外通信使用的主 IPv4 地址(不实际发包),失败回退 127.0.0.1。
func LocalIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "127.0.0.1"
	}
	defer conn.Close()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		return addr.IP.String()
	}
	return "127.0.0.1"
}

// LocalIPs 返回本机所有非回环 IPv4 地址,主出口地址排在最前,末尾附回环 127.0.0.1。
func LocalIPs() []string {
	var ips []string
	seen := map[string]bool{}
	add := func(ip string) {
		if ip != "" && !seen[ip] {
			seen[ip] = true
			ips = append(ips, ip)
		}
	}
	add(LocalIP())
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
				if v4 := ipnet.IP.To4(); v4 != nil {
					add(v4.String())
				}
			}
		}
	}
	add("127.0.0.1")
	return ips
}

// RecentSessions 返回去重后最近使用的连接配置,用于"历史连接"选择。
func (e *Engine) RecentSessions(limit int) ([]SessionInfo, error) {
	return e.store.RecentSessions(limit)
}

func (e *Engine) DataDir() string { return e.store.Dir() }


func normalizeHTTPURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "http://" + raw
	}
	if u, err := neturl.Parse(raw); err != nil || u.Host == "" {
		return ""
	}
	return raw
}

func (e *Engine) connectHTTP(cfg Config) error {
	url := normalizeHTTPURL(cfg.Address)
	if url == "" {
		return errors.New("请输入 URL,例如 http://39.107.191.77:8080/api/data")
	}
	jar, _ := cookiejar.New(nil)
	e.Lock()
	e.httpURL = url
	e.mode = cfg.Mode
	e.httpClient = &http.Client{
		Timeout: 10 * time.Second,
		Jar:     jar,
		// 不自动跟随重定向,直接呈现 3xx + Set-Cookie(Cookie 仍会存入 jar)
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	e.Unlock()
	if err := e.store.StartSession(string(cfg.Mode), url, ""); err != nil {
		e.Lock()
		e.httpURL, e.httpClient = "", nil
		e.Unlock()
		return fmt.Errorf("SQLite 会话创建失败: %w", err)
	}
	atomic.StoreInt64(&e.startedAt, time.Now().UnixNano())
	atomic.StoreInt32(&e.state, int32(StateConnected))
	e.emitLog("HTTP 就绪: " + url + "(发送框:第一行\"[方法] 路径\",可跟请求头行,空行后为 body;也可直接粘贴 curl 命令)")
	return nil
}

func isHeaderName(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	for _, r := range s {
		if r != '-' && !(r >= 'A' && r <= 'Z') && !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// prettyJSON 对 JSON 响应体做缩进美化,非 JSON 原样返回。
func prettyJSON(contentType string, data []byte) []byte {
	t := strings.TrimSpace(string(data))
	if !strings.Contains(contentType, "json") && !strings.HasPrefix(t, "{") && !strings.HasPrefix(t, "[") {
		return data
	}
	var buf bytes.Buffer
	if json.Indent(&buf, data, "", "  ") == nil {
		return buf.Bytes()
	}
	return data
}

func isHTTPMethod(s string) bool {
	switch strings.ToUpper(s) {
	case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS":
		return true
	}
	return false
}

// resolveHTTPTarget 把发送框里的路径/URL 解析成完整请求地址。
func resolveHTTPTarget(base, p string) string {
	if p == "" {
		return base
	}
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		return p
	}
	u, err := neturl.Parse(base)
	if err != nil {
		return base
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if q := strings.IndexByte(p, '?'); q >= 0 {
		u.Path, u.RawQuery = p[:q], p[q+1:]
	} else {
		u.Path, u.RawQuery = p, ""
	}
	return u.String()
}

// HTTPRequest 按发送框内容对 base URL 发起请求,复用同一 Cookie jar(登录后会话自动保持)。
// 格式:第一行 "[METHOD] [path]"(METHOD 省略则 GET);其后各行作为表单 body。
// 发送框为空则 GET base URL。请求与响应报文写入接收区并入库。
func (e *Engine) HTTPRequest(spec string) error {
	e.Lock()
	base, client := e.httpURL, e.httpClient
	e.Unlock()
	if base == "" || client == nil {
		return errors.New("尚未连接 HTTP")
	}
	if f := strings.Fields(spec); len(f) > 0 && f[0] == "curl" {
		return e.httpCURL(spec)
	}

	method, target := "GET", base
	headers := map[string]string{}
	body := ""
	if spec = strings.TrimRight(spec, "\n"); strings.TrimSpace(spec) != "" {
		lines := strings.Split(spec, "\n")
		tokens := strings.Fields(lines[0])
		idx := 0
		if len(tokens) > 0 && isHTTPMethod(tokens[0]) {
			method, idx = strings.ToUpper(tokens[0]), 1
		}
		if len(tokens) > idx {
			target = resolveHTTPTarget(base, tokens[idx])
		}
		// 请求头行(直到空行);空行或非头部行之后是 body
		i := 1
		for ; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "" {
				i++
				break
			}
			colon := strings.IndexByte(lines[i], ':')
			if colon > 0 && isHeaderName(lines[i][:colon]) {
				headers[strings.TrimSpace(lines[i][:colon])] = strings.TrimSpace(lines[i][colon+1:])
			} else {
				break
			}
		}
		if i < len(lines) {
			body = strings.TrimSpace(strings.Join(lines[i:], "\n"))
		}
	}

	var reqBody io.Reader
	if body != "" {
		reqBody = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, target, reqBody)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != "" { // JSON body 自动识别,否则按表单
		if strings.HasPrefix(body, "{") || strings.HasPrefix(body, "[") {
			req.Header.Set("Content-Type", "application/json")
		} else {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	for k, v := range headers { // 用户自定义头覆盖默认
		req.Header.Set(k, v)
	}

	e.emitLog(fmt.Sprintf("HTTP %s %s", method, target))
	// 请求报文入库(一条记录)
	var reqLog strings.Builder
	fmt.Fprintf(&reqLog, "%s %s\n", method, target)
	_ = req.Header.Write(&reqLog)
	if body != "" {
		reqLog.WriteString("\n")
		reqLog.WriteString(body)
	}
	e.storeSent([]byte(reqLog.String()))
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	elapsed := time.Since(start).Round(time.Millisecond)

	var b strings.Builder
	fmt.Fprintf(&b, "%s %s  (耗时 %s, %d 字节)\n", resp.Proto, resp.Status, elapsed, len(data))
	_ = resp.Header.Write(&b)
	b.WriteString("\n")
	b.Write(prettyJSON(resp.Header.Get("Content-Type"), data))
	e.receive("HTTP "+target, []byte(b.String()))
	return nil
}

// httpCURL 按 cURL 语义执行发送框里粘贴的 curl 命令:只解析参数,不经过 shell。
// 复用已连接 HTTP 的 Cookie jar;显示的正文与发送框的普通请求一样限 4 MiB。
func (e *Engine) httpCURL(command string) error {
	spec, err := ParseCURL(command)
	if err != nil {
		return fmt.Errorf("cURL 解析失败: %w", err)
	}
	e.emitLog("HTTP cURL " + spec.URL)
	_, err = e.DoHTTPRequest(context.Background(), spec)
	return err
}

func (e *Engine) Connect(cfg Config) (connectErr error) {
	e.Disconnect()
	e.Lock()
	captureKey := fmt.Sprintf("%s-%d", e.idPrefix, e.epoch)
	e.sessionBase = e.loadTraffic()
	e.Unlock()
	e.store.SetCaptureKey(captureKey)
	atomic.StoreInt32(&e.state, int32(StateConnecting))
	defer func() {
		if connectErr != nil {
			atomic.StoreInt32(&e.state, int32(StateError))
			atomic.AddUint64(&e.errCount, 1)
		}
	}()
	if cfg.Mode == ModeHTTPClient {
		return e.connectHTTP(cfg)
	}
	usesSerial := cfg.Mode == ModeSerial || cfg.Mode == ModeSerialServer
	usesNetwork := cfg.Mode != ModeSerial
	if usesSerial {
		if cfg.Baud <= 0 || cfg.DataBits < 5 || cfg.DataBits > 8 || (cfg.StopBits != 1 && cfg.StopBits != 2) {
			return errors.New("串口参数无效")
		}
		if cfg.SerialName == "" {
			return errors.New("请选择串口")
		}
	}
	if usesNetwork && cfg.Address == "" {
		return errors.New("请输入 IP:端口")
	}

	var p io.ReadWriteCloser
	var listener net.Listener
	var clients []net.Conn
	var udp *net.UDPConn
	var peer *net.UDPAddr
	var udpDialed bool
	var err error
	if usesSerial {
		p, err = OpenSerialPort(cfg.SerialName, serialMode(cfg))
		if err != nil {
			return err
		}
	}

	protocol, role := cfg.Protocol, cfg.Role
	switch cfg.Mode {
	case ModeTCPServer:
		protocol, role = "TCP", "服务端"
	case ModeTCPClient:
		protocol, role = "TCP", "客户端"
	case ModeUDPServer:
		protocol, role = "UDP", "服务端"
	case ModeUDPClient:
		protocol, role = "UDP", "客户端"
	}
	if usesNetwork {
		if protocol == "TCP" {
			if role == "服务端" {
				listener, err = net.Listen("tcp", cfg.Address)
			} else {
				var client net.Conn
				client, err = net.DialTimeout("tcp", cfg.Address, tcpDialTimeout)
				if err == nil {
					clients = append(clients, client)
				}
			}
		} else {
			peer, err = net.ResolveUDPAddr("udp", cfg.Address)
			if err == nil {
				if role == "服务端" {
					udp, err = net.ListenUDP("udp", peer)
					peer = nil
				} else {
					udp, err = net.DialUDP("udp", nil, peer)
					udpDialed = err == nil
				}
			}
		}
		if err != nil {
			if p != nil {
				_ = p.Close()
			}
			return err
		}
	}

	e.Lock()
	e.port, e.listener, e.clients = p, listener, make(map[net.Conn]*trackedConnection)
	e.udp, e.udpPeer, e.udpDialed = udp, peer, udpDialed
	e.udpPeers = make(map[string]*udpPeerState)
	e.bridge = cfg.Mode == ModeSerialServer
	e.serialEndpoint = cfg.SerialName
	e.serialNote = SerialPortNotice(p)
	e.latestConnection = ""
	e.mode = cfg.Mode
	epoch := e.epoch
	initialClients := make([]*trackedConnection, 0, len(clients))
	for _, client := range clients {
		initialClients = append(initialClients, e.addTCPConnection(client, epoch, false))
	}
	if cfg.Mode == ModeTCPClient && cfg.AutoReconnect {
		e.reconnectAddr = cfg.Address
		e.reconnectStop = make(chan struct{})
		e.reconnectInterval = cfg.ReconnectInterval
	} else {
		e.reconnectAddr = ""
		e.reconnectStop = nil
	}
	e.Unlock()
	if udp != nil && peer != nil {
		e.udpPeerFor(peer.String(), udp.LocalAddr().String())
	}
	endpoint := cfg.Address
	if cfg.Mode == ModeSerial {
		endpoint = cfg.SerialName
	}
	parameters := fmt.Sprintf("serial=%s,baud=%d,data=%d,parity=%s,stop=%d,protocol=%s,role=%s",
		cfg.SerialName, cfg.Baud, cfg.DataBits, cfg.Parity, cfg.StopBits, protocol, role)
	if note := SerialPortNotice(p); note != "" {
		parameters = fmt.Sprintf("serial=%s,backend=VirtualCOM,protocol=%s,role=%s", cfg.SerialName, protocol, role)
		e.emitLog(note)
	}
	if err := e.store.StartSession(string(cfg.Mode), endpoint, parameters); err != nil {
		atomic.StoreInt32(&e.state, int32(StateDisconnected))
		e.Disconnect()
		return fmt.Errorf("SQLite 会话创建失败: %w", err)
	}
	atomic.StoreInt64(&e.startedAt, time.Now().UnixNano())
	atomic.StoreInt32(&e.state, int32(StateConnected))
	if p != nil {
		go e.readSerial(p, epoch)
	}
	if listener != nil {
		go e.acceptLoop(listener, epoch)
	}
	for _, client := range initialClients {
		go e.readTCP(client)
	}
	if udp != nil {
		go e.readUDP(udp, epoch)
	}
	e.emitLog(fmt.Sprintf("已启动 %s %s", cfg.Mode, endpoint))
	return nil
}

func serialMode(cfg Config) *serial.Mode {
	mode := &serial.Mode{BaudRate: cfg.Baud, DataBits: cfg.DataBits, StopBits: serial.OneStopBit, Parity: serial.NoParity}
	if cfg.StopBits == 2 {
		mode.StopBits = serial.TwoStopBits
	}
	switch cfg.Parity {
	case "奇校验":
		mode.Parity = serial.OddParity
	case "偶校验":
		mode.Parity = serial.EvenParity
	}
	return mode
}

func (e *Engine) Disconnect() {
	e.Lock()
	previous := ConnState(atomic.SwapInt32(&e.state, int32(StateDisconnected)))
	sessionKey := fmt.Sprintf("%s-%d", e.idPrefix, e.epoch)
	e.epoch++
	stop := e.reconnectStop
	e.reconnectStop = nil
	e.reconnectAddr = ""
	p, listener, clients, udp := e.port, e.listener, e.clients, e.udp
	mode, serialEndpoint := e.mode, e.serialEndpoint
	// 手动断开也要留一条记录,否则日志里只有"对端断开",看不出这次是自己点的。
	// 本端角色看是否在监听,不看已有连接:服务端没有客户端连进来时也得算服务端。
	inbound, remote := listener != nil || (udp != nil && !e.udpDialed), ""
	for _, c := range clients {
		if len(clients) == 1 {
			remote = c.conn.RemoteAddr().String()
		}
	}
	e.port, e.listener, e.clients, e.udp, e.udpPeer, e.udpPeers = nil, nil, nil, nil, nil, nil
	e.udpDialed, e.bridge = false, false
	e.serialEndpoint = ""
	e.serialNote = ""
	e.latestConnection = ""
	e.httpURL, e.httpClient = "", nil
	traffic := e.sessionTrafficLocked()
	e.Unlock()
	if stop != nil {
		close(stop)
	}
	if previous == StateConnected || previous == StateConnecting || previous == StateReconnecting {
		reason := DisconnectReason{Side: SideLocal, Detail: "用户在本程序上断开"}
		started := time.Unix(0, atomic.LoadInt64(&e.startedAt))
		var msg string
		if mode == ModeSerial {
			msg = serialDisconnectLine(serialEndpoint, time.Since(started), traffic.serialRX, traffic.serialTX, reason)
		} else {
			msg = disconnectLine("连接已断开", remote, inbound, time.Since(started), disconnectStats{
				RXBytes: traffic.rxBytes,
				TXBytes: traffic.txBytes,
				RXCount: traffic.rxCount,
				TXCount: traffic.txCount,
			}, reason)
		}
		e.emitLog(msg)
		e.recordEventForSession(sessionKey, msg)
	}
	if err := e.store.EndSessionUID(sessionKey); err != nil {
		e.emitLog("SQLite 会话关闭失败: " + err.Error())
	}
	if p != nil {
		_ = p.Close()
	}
	if listener != nil {
		_ = listener.Close()
	}
	for client := range clients {
		_ = client.Close()
	}
	if udp != nil {
		_ = udp.Close()
	}
}

func (e *Engine) Close() {
	e.Disconnect()
	e.removeAllVirtualSerials()
	if err := e.store.Close(); err != nil {
		e.emitLog("SQLite Recorder 关闭异常: " + err.Error())
	}
}

func ParseData(input string, asHex bool, eol string) ([]byte, error) {
	if asHex {
		data, err := hex.DecodeString(strings.Join(strings.Fields(input), ""))
		if err != nil {
			return nil, fmt.Errorf("HEX 格式错误: %w", err)
		}
		return data, nil
	}
	return []byte(input + map[string]string{"LF": "\n", "CR": "\r", "CRLF": "\r\n"}[eol]), nil
}

func (e *Engine) Send(input string, asHex bool, eol string) error {
	e.Lock()
	mode := e.mode
	e.Unlock()
	if mode == ModeHTTPClient {
		return e.HTTPRequest(input)
	}
	data, err := ParseData(input, asHex, eol)
	if err != nil {
		return err
	}
	e.Lock()
	p, listener, udp, n := e.port, e.listener, e.udp, len(e.clients)
	e.Unlock()
	switch {
	case p != nil:
		err = e.writeSerial(data)
	case listener != nil || n > 0:
		err = e.broadcast(data, true)
	case udp != nil:
		err = e.sendUDP(data, true)
	default:
		return errors.New("尚未连接")
	}
	if err == nil {
		e.rememberSend(input)
		e.storeSent(data)
	}
	return err
}

func (e *Engine) SendNetwork(input string, asHex bool, eol string) error {
	data, err := ParseData(input, asHex, eol)
	if err != nil {
		return err
	}
	if err = e.broadcast(data, true); err != nil {
		return err
	}
	e.rememberSend(input)
	atomic.AddUint64(&e.txCount, 1)
	atomic.AddUint64(&e.txBytes, uint64(len(data)))
	return nil
}
func (e *Engine) SendUDP(input string, asHex bool, eol string) error {
	data, err := ParseData(input, asHex, eol)
	if err != nil {
		return err
	}
	e.Lock()
	peer := e.udpPeer
	e.Unlock()
	if peer == nil {
		return errors.New("暂无 UDP 对端")
	}
	if err = e.SendToUDP(peer.String(), data); err != nil {
		return err
	}
	e.rememberSend(input)
	return nil
}

func (e *Engine) acceptLoop(listener net.Listener, epoch uint64) {
	for {
		client, err := listener.Accept()
		if err != nil {
			e.Lock()
			active := e.listener == listener && e.epoch == epoch
			if active {
				atomic.StoreInt32(&e.state, int32(StateDisconnected))
			}
			e.Unlock()
			if active {
				msg := "TCP 监听错误: " + err.Error()
				if closed := e.recordPassiveDisconnectEvent(epoch, msg); closed {
					e.emitLog(msg)
					e.notifyClosed(epoch)
				} else {
					e.emitLog(msg)
				}
			}
			return
		}
		e.Lock()
		if e.clients == nil || e.listener != listener || e.epoch != epoch {
			e.Unlock()
			_ = client.Close()
			return
		}
		if e.maxConnections > 0 && len(e.clients) >= e.maxConnections {
			e.Unlock()
			_ = client.Close()
			e.emitLog("TCP 客户端已拒绝(达到最大连接数): " + client.RemoteAddr().String())
			continue
		}
		connection := e.addTCPConnection(client, epoch, true)
		e.Unlock()
		e.emitLog("TCP 客户端已连接: " + client.RemoteAddr().String())
		go e.readTCP(connection)
	}
}

func (e *Engine) readTCP(connection *trackedConnection) {
	client := connection.conn
	var readErr error // 断开原因靠它区分:本端关的、对端关的,还是链路出错
	defer func() {
		_ = client.Close()
		e.Lock()
		active := e.clients != nil && e.clients[client] == connection && e.epoch == connection.epoch
		if active {
			delete(e.clients, client)
			if e.latestConnection == connection.id {
				e.latestConnection = ""
			}
		}
		mode := e.mode
		manual := atomic.LoadUint32(&connection.manualClose) == 1
		reconnect := e.reconnectAddr != "" && !manual
		if active && mode == ModeTCPClient && !reconnect {
			atomic.StoreInt32(&e.state, int32(StateDisconnected))
		}
		stop := e.reconnectStop
		e.Unlock()
		if active {
			reason := classifyDisconnect(readErr, manual)
			msg := disconnectLine("TCP 连接已断开", client.RemoteAddr().String(), connection.inbound,
				time.Since(connection.connectedAt), disconnectStats{
					RXBytes: atomic.LoadUint64(&connection.rxBytes),
					TXBytes: atomic.LoadUint64(&connection.txBytes),
					RXCount: atomic.LoadUint64(&connection.rxCount),
					TXCount: atomic.LoadUint64(&connection.txCount),
				}, reason)
			if mode == ModeTCPClient && !reconnect {
				closed := e.recordPassiveDisconnectEvent(connection.epoch, msg)
				e.emitLog(msg)
				if closed {
					e.notifyClosed(connection.epoch)
				}
			} else {
				e.emitLog(msg)
				e.recordEventAt(connection.epoch, msg)
				if mode == ModeTCPClient && reconnect {
					// 被动断开,自动重连(指数退避);UI 通过状态栏观察状态
					atomic.StoreInt32(&e.state, int32(StateReconnecting))
					e.emitLog("TCP 连接断开,自动重连中...")
					go e.reconnectTCP(connection.epoch, stop)
				}
			}
		}
	}()
	buf := make([]byte, 4096)
	for {
		n, err := client.Read(buf)
		if n > 0 {
			e.Lock()
			active := e.clients != nil && e.clients[client] == connection && e.epoch == connection.epoch
			bridge := active && e.bridge
			if bridge {
				e.latestConnection = connection.id
			}
			e.Unlock()
			if active {
				atomic.AddUint64(&connection.rxCount, 1)
				atomic.AddUint64(&connection.rxBytes, uint64(n))
				atomic.AddUint64(&e.networkRXBytes, uint64(n))
				e.receivePacket(connection.epoch, e.newPacket("RX", "TCP", connection.id, client.RemoteAddr().String(), "TCP "+client.RemoteAddr().String(), "network", buf[:n]))
			}
			if bridge && active {
				if writeErr := e.writeSerialAt(buf[:n], connection.epoch); writeErr != nil {
					e.emitLog("串口写入错误: " + writeErr.Error())
				} else {
					e.recordPacketAt(connection.epoch, e.newPacket("TX", "SERIAL", connection.id, e.serialAddress(), "NET→SERIAL", "serial", buf[:n]))
				}
			}
		}
		if err != nil {
			readErr = err
			return
		}
	}
}

func (e *Engine) readUDP(conn *net.UDPConn, epoch uint64) {
	buf := make([]byte, 65535)
	for {
		n, peer, err := conn.ReadFromUDP(buf)
		if n > 0 {
			e.Lock()
			active := e.udp == conn && e.epoch == epoch
			if active {
				e.udpPeer = peer
			}
			bridge := active && e.bridge
			e.Unlock()
			if active {
				state := e.udpPeerFor(peer.String(), conn.LocalAddr().String())
				atomic.AddUint64(&state.rxCount, 1)
				atomic.AddUint64(&state.rxBytes, uint64(n))
				atomic.AddUint64(&e.networkRXBytes, uint64(n))
				e.receivePacket(epoch, e.newPacket("RX", "UDP", state.id, peer.String(), "UDP "+peer.String(), "network", buf[:n]))
			}
			if bridge && active {
				if writeErr := e.writeSerialAt(buf[:n], epoch); writeErr != nil {
					e.emitLog("串口写入错误: " + writeErr.Error())
				} else {
					state := e.udpPeerFor(peer.String(), conn.LocalAddr().String())
					e.recordPacketAt(epoch, e.newPacket("TX", "SERIAL", state.id, e.serialAddress(), "NET→SERIAL", "serial", buf[:n]))
				}
			}
		}
		if err != nil {
			e.Lock()
			active := e.udp == conn && e.epoch == epoch
			if active {
				e.udp, e.udpPeer, e.udpDialed = nil, nil, false
				atomic.StoreInt32(&e.state, int32(StateDisconnected))
			}
			e.Unlock()
			if active {
				msg := "UDP 监听错误: " + err.Error()
				if closed := e.recordPassiveDisconnectEvent(epoch, msg); closed {
					e.emitLog(msg)
					e.notifyClosed(epoch)
				} else {
					e.emitLog(msg)
				}
			}
			return
		}
	}
}

func (e *Engine) readSerial(p io.ReadWriteCloser, epoch uint64) {
	defer p.Close()
	buf := make([]byte, 4096)
	for {
		n, err := p.Read(buf)
		if n > 0 {
			e.Lock()
			active := e.port == p && e.epoch == epoch
			bridge := active && e.bridge
			e.Unlock()
			if active {
				atomic.AddUint64(&e.serialRXBytes, uint64(n))
				e.receivePacket(epoch, e.newPacket("RX", "SERIAL", "", e.serialAddress(), "串口", "serial", buf[:n]))
			}
			if bridge && active {
				if writeErr := e.forwardNetwork(buf[:n], epoch); writeErr != nil {
					e.emitLog("网络写入错误: " + writeErr.Error())
				}
			}
		}
		if err != nil {
			e.Lock()
			active := e.port == p && e.epoch == epoch
			endpoint := e.serialEndpoint
			traffic := e.sessionTrafficLocked()
			if active {
				e.port = nil
				atomic.StoreInt32(&e.state, int32(StateDisconnected))
			}
			e.Unlock()
			if active {
				reason := classifySerialDisconnect(err, false)
				msg := serialDisconnectLine(endpoint, time.Since(time.Unix(0, atomic.LoadInt64(&e.startedAt))),
					traffic.serialRX, traffic.serialTX, reason)
				if closed := e.recordPassiveDisconnectEvent(epoch, msg); closed {
					e.emitLog(msg)
					e.notifyClosed(epoch)
				} else {
					e.emitLog(msg)
				}
			}
			return
		}
	}
}

func (e *Engine) receive(source string, data []byte) {
	e.Lock()
	epoch := e.epoch
	e.Unlock()
	e.receivePacket(epoch, e.newPacket("RX", "", "", "", source, "", data))
}

func (e *Engine) receivePacket(epoch uint64, packet Packet) {
	e.receivePacketWithDisplay(epoch, packet, packet.Source, packet.Data)
}

// receivePacketWithDisplay stores the immutable raw event while allowing the
// monitor/log callback to receive a formatted representation of the same response.
func (e *Engine) receivePacketWithDisplay(epoch uint64, packet Packet, displaySource string, displayData []byte) {
	packet.epoch = epoch
	packet.SessionKey = fmt.Sprintf("%s-%d", e.idPrefix, epoch)
	e.Lock()
	if e.epoch != epoch {
		e.Unlock()
		return
	}
	onData := e.onData
	e.Unlock()
	atomic.AddUint64(&e.rxCount, 1)
	atomic.AddUint64(&e.rxBytes, uint64(len(packet.Data)))
	if err := e.emitPacket(packet); err != nil {
		e.emitLog("SQLite 写入失败: " + err.Error())
	}
	if onData != nil {
		onData(displaySource, append([]byte(nil), displayData...))
	}
}

func (e *Engine) recordPacketAt(epoch uint64, packet Packet) {
	packet.epoch = epoch
	packet.SessionKey = fmt.Sprintf("%s-%d", e.idPrefix, epoch)
	e.recordPacket(packet)
}

func (e *Engine) recordPacket(packet Packet) {
	if err := e.emitPacket(packet); err != nil {
		e.emitLog("SQLite 写入失败: " + err.Error())
	}
}

func (e *Engine) emitPacket(packet Packet) error {
	e.Lock()
	active := packet.epoch == e.epoch
	e.Unlock()
	if !active {
		return nil
	}
	stored := packet
	stored.Data = append([]byte(nil), packet.Data...)
	var err error
	if e.store != nil {
		err = e.store.Record(stored)
	}
	e.Lock()
	fn := e.onPacket
	e.Unlock()
	if fn != nil {
		callback := packet
		callback.Data = append([]byte(nil), packet.Data...)
		fn(callback)
	}
	return err
}

func (e *Engine) serialAddress() string {
	e.Lock()
	address := e.serialEndpoint
	e.Unlock()
	return address
}

func (e *Engine) writeSerial(data []byte) error {
	e.Lock()
	epoch := e.epoch
	e.Unlock()
	return e.writeSerialAt(data, epoch)
}
func (e *Engine) writeSerialAt(data []byte, epoch uint64) error {
	e.serialWrite.Lock()
	defer e.serialWrite.Unlock()
	e.Lock()
	p, active := e.port, e.epoch == epoch
	e.Unlock()
	if p == nil || !active {
		return errors.New("串口未连接")
	}
	n, err := p.Write(data)
	if n > 0 {
		atomic.AddUint64(&e.serialTXBytes, uint64(n))
	}
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	return err
}
func (e *Engine) forwardNetwork(data []byte, epoch uint64) error {
	e.Lock()
	if e.epoch != epoch {
		e.Unlock()
		return nil
	}
	hasTCP, udp, latest, latestOnly := len(e.clients) > 0, e.udp, e.latestConnection, e.bridgeReplyLatest
	e.Unlock()
	if hasTCP {
		if latestOnly {
			c := e.connectionByID(latest)
			if c == nil || c.epoch != epoch {
				return nil
			}
			if err := e.writeTCP(c, data); err != nil {
				return err
			}
			e.recordPacketAt(epoch, e.newPacket("TX", "TCP", c.id, c.conn.RemoteAddr().String(), "SERIAL→NET", "network", data))
			return nil
		}
		return e.broadcastPackets(data, false, "SERIAL→NET", epoch)
	}
	if udp != nil {
		return e.sendUDPBridge(data, epoch)
	}
	return nil
}
func (e *Engine) broadcast(data []byte, requireClient bool) error {
	e.Lock()
	epoch := e.epoch
	e.Unlock()
	return e.broadcastPackets(data, requireClient, "发送", epoch)
}
func (e *Engine) broadcastPackets(data []byte, requireClient bool, source string, epoch uint64) error {
	e.Lock()
	clients := make([]*trackedConnection, 0, len(e.clients))
	if e.epoch == epoch {
		for _, c := range e.clients {
			clients = append(clients, c)
		}
	}
	e.Unlock()
	if requireClient && len(clients) == 0 {
		return errors.New("暂无 TCP 客户端连接")
	}
	var result error
	for _, c := range clients {
		if err := e.writeTCP(c, data); err != nil {
			result = errors.Join(result, err)
			continue
		}
		e.recordPacketAt(epoch, e.newPacket("TX", "TCP", c.id, c.conn.RemoteAddr().String(), source, "network", data))
	}
	return result
}

func (e *Engine) writeTCP(connection *trackedConnection, data []byte) error {
	if !e.isActiveConnection(connection) {
		return errors.New("TCP Connection 已断开")
	}
	connection.writeMu.Lock()
	defer connection.writeMu.Unlock()
	_ = connection.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	n, err := connection.conn.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if n > 0 {
		atomic.AddUint64(&e.networkTXBytes, uint64(n))
	}
	if err == nil {
		atomic.AddUint64(&connection.txCount, 1)
		atomic.AddUint64(&connection.txBytes, uint64(n))
	}
	return err
}

func (e *Engine) sendUDP(data []byte, requirePeer bool) error {
	e.Lock()
	conn, peer, epoch := e.udp, e.udpPeer, e.epoch
	e.Unlock()
	if conn == nil {
		return errors.New("UDP 未连接")
	}
	if peer == nil {
		if requirePeer {
			return errors.New("尚未收到 UDP 数据，无法确定回复目标")
		}
		return nil
	}
	return e.writeUDP(conn, epoch, peer, data)
}

func (e *Engine) sendUDPBridge(data []byte, epoch uint64) error {
	e.Lock()
	conn, peer := e.udp, e.udpPeer
	if e.epoch != epoch {
		e.Unlock()
		return nil
	}
	e.Unlock()
	if conn == nil || peer == nil {
		return nil
	}
	if err := e.writeUDP(conn, epoch, peer, data); err != nil {
		return err
	}
	state := e.udpPeerFor(peer.String(), conn.LocalAddr().String())
	e.recordPacket(e.newPacket("TX", "UDP", state.id, peer.String(), "SERIAL→NET", "network", data))
	return nil
}

func (e *Engine) writeUDP(conn *net.UDPConn, epoch uint64, peer *net.UDPAddr, data []byte) error {
	e.networkWrite.Lock()
	defer e.networkWrite.Unlock()
	e.Lock()
	active, dialed := e.udp == conn && e.epoch == epoch, e.udpDialed
	e.Unlock()
	if !active {
		return errors.New("UDP 已断开")
	}
	var n int
	var err error
	if dialed {
		if conn.RemoteAddr().String() != peer.String() {
			return errors.New("UDP 客户端只能发送到配置的目标；选择服务端模式可发送到任意对端")
		}
		n, err = conn.Write(data)
	} else {
		n, err = conn.WriteToUDP(data, peer)
	}
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if n > 0 {
		atomic.AddUint64(&e.networkTXBytes, uint64(n))
	}
	if err == nil {
		state := e.udpPeerFor(peer.String(), conn.LocalAddr().String())
		atomic.AddUint64(&state.txCount, 1)
		atomic.AddUint64(&state.txBytes, uint64(n))
	}
	return err
}

func (e *Engine) emitLog(text string) {
	e.Lock()
	fn := e.onLog
	e.Unlock()
	if fn != nil {
		fn(text)
	}
}
