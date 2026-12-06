package core

import (
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/term"
)

type vBridge struct {
	id        int
	addr      string
	link      string
	master    io.ReadWriteCloser // 应用读写端
	close     func()             // 关闭并清理设备
	mu        sync.Mutex
	conn      net.Conn
	stop      chan struct{}
	once      sync.Once
	dropped   uint64 // 断线/重连期间被丢弃的字节数(原子)
	sessionID int64  // 该桥接的 SQLite 会话 ID
}

// VSerialInfo 描述一个后台虚拟串口桥接。
type VSerialInfo struct {
	ID   int
	Addr string
	Link string
}

// vserialDevice 是一个虚拟串口设备:master 为应用读写端,link 为用户可见的设备路径/名称。
type vserialDevice struct {
	master io.ReadWriteCloser
	link   string
	close  func()
}

// ErrVSerialDeveloping 表示当前平台的虚拟串口还在开发中,尚未开放。
var ErrVSerialDeveloping = errors.New("虚拟串口功能开发中,Windows 版暂未开放")

// makeRaw 便于测试注入 term.MakeRaw 的失败路径,默认即 term.MakeRaw。
var makeRaw = term.MakeRaw

// vDial 便于测试让拨号卡在半途。带超时:目标不通时不必等系统默认的 75 秒才重试。
var vDial = func(network, addr string) (net.Conn, error) {
	return net.DialTimeout(network, addr, tcpDialTimeout)
}

// AddVirtualSerial 连接一个 TCP 端点并新建一个后台虚拟串口桥接,
// 与主连接及其它桥接互不影响,可同时存在多个。设备常驻:TCP 断开会自动重连。
func (e *Engine) AddVirtualSerial(addr string) (VSerialInfo, error) {
	if addr == "" {
		return VSerialInfo{}, fmt.Errorf("请输入要桥接的 IP:端口")
	}
	dev, err := newVserialDevice()
	if err != nil {
		return VSerialInfo{}, err
	}

	e.Lock()
	e.vseq++
	id := e.vseq
	e.Unlock()

	// TCP 连接放到后台:服务端未启动时也允许先创建虚拟串口,
	// 由 vDialLoop 统一负责首次连接与断线重连(conn 初始为 nil)。
	sessionID, err := e.store.NewSession("虚拟串口", addr, "")
	if err != nil {
		dev.close()
		return VSerialInfo{}, err
	}
	b := &vBridge{id: id, addr: addr, link: dev.link, master: dev.master, close: dev.close, stop: make(chan struct{}), sessionID: sessionID}
	e.Lock()
	e.vbridges[id] = b
	e.Unlock()

	go e.vPtmxReader(b) // 虚拟串口 → 当前网络连接(常驻)
	go e.vDialLoop(b)   // 网络 → 虚拟串口,首次连接与断线重连走同一套机制

	e.emitLog(fmt.Sprintf("虚拟串口 #%d 已创建: %s ↔ %s(后台自动连接)", id, dev.link, addr))
	return VSerialInfo{ID: id, Addr: addr, Link: dev.link}, nil
}

// vPtmxReader 常驻:把虚拟串口写入的数据发往当前 TCP 连接。
// 断线/重连期间无连接时数据会被丢弃:不缓存、不补发,但必须计数并告警,禁止静默丢失。
func (e *Engine) vPtmxReader(b *vBridge) {
	buf := make([]byte, 4096)
	dropping := false
	for {
		n, err := b.master.Read(buf)
		if n > 0 {
			if err := e.store.ReceivedForSession(b.sessionID, fmt.Sprintf("虚拟串口 #%d 发送", b.id), buf[:n]); err != nil {
				e.emitLog(fmt.Sprintf("SQLite 事件写入失败: %v", err))
			}
			b.mu.Lock()
			c := b.conn
			b.mu.Unlock()
			lost := false
			if c == nil {
				lost = true // 重连中,无连接可写
			} else if _, werr := c.Write(buf[:n]); werr != nil {
				lost = true // 连接刚好断开,写入失败
			}
			if lost {
				atomic.AddUint64(&b.dropped, uint64(n))
				if !dropping {
					e.emitLog(fmt.Sprintf("虚拟串口 #%d 无连接,串口数据被丢弃(累计 %d 字节)", b.id, atomic.LoadUint64(&b.dropped)))
					dropping = true
				}
			} else {
				dropping = false
			}
		}
		if err != nil {
			return // ptmx 关闭,桥接已拆除
		}
	}
}

// vDialLoop 把 TCP 数据泵入虚拟串口;首次连接与断线重连走同一套机制,
// 连不上则每 2s 重试,直到桥接被移除。
func (e *Engine) vDialLoop(b *vBridge) {
	for {
		conn := e.vConnect(b)
		if conn == nil {
			return // stop 已关闭,桥接被移除
		}
		// 拨号可能阻塞很久,期间桥接可能已被移除。RemoveVirtualSerial 先关 stop
		// 再在 b.mu 下取走 conn,这里在同一把锁下查 stop:要么被它取走关掉,
		// 要么这里看到已停止自己关掉,不会留下没人关的连接。
		b.mu.Lock()
		select {
		case <-b.stop:
			b.mu.Unlock()
			_ = conn.Close()
			return
		default:
		}
		b.conn = conn
		b.mu.Unlock()
		e.emitLog(fmt.Sprintf("虚拟串口 #%d 已连接 %s", b.id, b.addr))

		// 网络 → 虚拟串口,逐块写入并记录到 SQLite
		rbuf := make([]byte, 4096)
		for {
			n, rerr := conn.Read(rbuf)
			if n > 0 {
				_, _ = b.master.Write(rbuf[:n])
				if err := e.store.ReceivedForSession(b.sessionID, fmt.Sprintf("虚拟串口 #%d 接收", b.id), rbuf[:n]); err != nil {
					e.emitLog(fmt.Sprintf("SQLite 事件写入失败: %v", err))
				}
			}
			if rerr != nil {
				break
			}
		}

		b.mu.Lock()
		if b.conn == conn {
			b.conn = nil
		}
		b.mu.Unlock()
		_ = conn.Close()

		select {
		case <-b.stop:
			return
		default:
		}
		e.emitLog(fmt.Sprintf("虚拟串口 #%d 到 %s 的连接断开,重连中...", b.id, b.addr))
		select {
		case <-b.stop:
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// vConnect 建立到 b.addr 的 TCP 连接;失败则每 2s 重试。返回 nil 表示桥接已被移除。
func (e *Engine) vConnect(b *vBridge) net.Conn {
	for {
		c, err := vDial("tcp", b.addr)
		if err == nil {
			return c
		}
		e.emitLog(fmt.Sprintf("虚拟串口 #%d 连接 %s 失败: %v", b.id, b.addr, err))
		select {
		case <-b.stop:
			return nil
		case <-time.After(2 * time.Second):
		}
	}
}

// RemoveVirtualSerial 停止并清理指定桥接,幂等。
func (e *Engine) RemoveVirtualSerial(id int) {
	e.Lock()
	b := e.vbridges[id]
	delete(e.vbridges, id)
	e.Unlock()
	if b == nil {
		return
	}
	b.once.Do(func() { close(b.stop) })
	b.mu.Lock()
	c := b.conn
	b.conn = nil
	b.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
	if b.close != nil {
		b.close()
	}
	e.store.EndSessionID(b.sessionID)
	e.emitLog(fmt.Sprintf("虚拟串口 #%d 已停止", id))
}

// ListVirtualSerials 返回当前所有后台虚拟串口桥接(按 id 升序)。
func (e *Engine) ListVirtualSerials() []VSerialInfo {
	e.Lock()
	out := make([]VSerialInfo, 0, len(e.vbridges))
	for _, b := range e.vbridges {
		out = append(out, VSerialInfo{ID: b.id, Addr: b.addr, Link: b.link})
	}
	e.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (e *Engine) removeAllVirtualSerials() {
	e.Lock()
	ids := make([]int, 0, len(e.vbridges))
	for id := range e.vbridges {
		ids = append(ids, id)
	}
	e.Unlock()
	for _, id := range ids {
		e.RemoveVirtualSerial(id)
	}
}
