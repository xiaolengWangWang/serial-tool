//go:build windows

package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/lxn/walk"
	"serial-tool/core"
)

// Packet is a captured data frame shown in the packet table.
type Packet struct {
	Raw       core.Packet
	TS        time.Time
	Direction string // "RX" or "TX"
	Hex       string
	ASCII     string
	Length    int
	Note      string // 如 Modbus 异常应答的含义，显示在 HEX 列字节之后（HEX 列最宽，不被截断）
}

// packetTableModel is owned by the Walk UI thread. Background capture must dispatch via Synchronize.
type packetTableModel struct {
	walk.TableModelBase
	all                   []Packet
	visible               []Packet
	since                 time.Time
	transport, connection string
	keyword, direction    string
	paused, pending       bool
}

func (m *packetTableModel) RowCount() int { return len(m.visible) }

func (m *packetTableModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.visible) {
		return ""
	}
	p := m.visible[row]
	switch col {
	case 0:
		return p.TS.Format("15:04:05.000")
	case 1:
		return p.Direction
	case 2:
		if p.Note != "" {
			return p.Hex + " → " + p.Note
		}
		return p.Hex
	case 3:
		return p.ASCII
	case 4:
		return fmt.Sprintf("%d B", p.Length)
	case 5:
		return p.Raw.Transport
	case 6:
		return p.Raw.Endpoint
	case 7:
		return p.Raw.ConnectionID
	}
	return ""
}

func (m *packetTableModel) add(p Packet, kw, dir string) {
	m.keyword, m.direction = kw, dir
	m.all = append(m.all, p)
	if m.paused {
		// While paused, keep a strict 8,000-packet buffer; the UI is frozen and
		// should resume from a predictable bounded snapshot.
		if len(m.all) > 8000 {
			evicted := len(m.all) - 8000
			clear(m.all[:evicted])
			m.all = m.all[evicted:]
		}
		m.pending = true
		return
	}
	if len(m.all) > 10000 {
		// visible is an ordered subset of all. Count matching evicted rows,
		// rather than evaluating filters for every retained packet again.
		evicted := len(m.all) - 8000
		drop := 0
		for _, old := range m.all[:evicted] {
			if m.matches(old, kw, dir, m.since) {
				drop++
			}
		}
		clear(m.all[:evicted])
		m.all = m.all[evicted:]
		// Guard against stale or externally changed filter state.
		if drop > len(m.visible) {
			m.refilter(kw, dir, m.since)
			return
		}
		clear(m.visible[:drop])
		m.visible = m.visible[drop:]
		if m.matches(p, kw, dir, m.since) {
			m.visible = append(m.visible, p)
		}
		m.PublishRowsReset()
		return
	}
	if m.matches(p, kw, dir, m.since) {
		m.visible = append(m.visible, p)
		m.PublishRowsInserted(len(m.visible)-1, len(m.visible)-1)
	}
}

func (m *packetTableModel) matches(p Packet, kw, dir string, since time.Time) bool {
	if m.transport != "" && m.transport != "全部协议" && p.Raw.Transport != m.transport {
		return false
	}
	if strings.HasPrefix(m.connection, "id:") && p.Raw.ConnectionID != strings.TrimPrefix(m.connection, "id:") {
		return false
	}
	if m.connection != "" && !strings.HasPrefix(m.connection, "id:") && !strings.Contains(strings.ToLower(p.Raw.ConnectionID+" "+p.Raw.Endpoint), strings.ToLower(m.connection)) {
		return false
	}
	if !since.IsZero() && p.TS.Before(since) {
		return false
	}
	if dir != "" && dir != dirAll && p.Direction != dir {
		return false
	}
	if kw != "" {
		kl := strings.ToLower(kw)
		if !strings.Contains(strings.ToLower(p.Hex), kl) &&
			!strings.Contains(strings.ToLower(p.ASCII+" "+p.Note+" "+p.Raw.ConnectionID+" "+p.Raw.Endpoint+" "+p.Raw.Source+" "+p.Raw.Transport), kl) {
			return false
		}
	}
	return true
}

func (m *packetTableModel) refilter(kw, dir string, since time.Time) {
	m.keyword, m.direction, m.since = kw, dir, since
	if m.paused {
		m.pending = true
		return
	}
	m.pending = false
	m.visible = m.visible[:0]
	for _, p := range m.all {
		if m.matches(p, kw, dir, since) {
			m.visible = append(m.visible, p)
		}
	}
	m.PublishRowsReset()
}

func (m *packetTableModel) exportText() string {
	var b strings.Builder
	for _, p := range m.visible {
		b.WriteString(fmt.Sprintf("[%s %s %s %s %s] %s\r\n", p.TS.Format("2006-01-02 15:04:05.000"), p.Direction, p.Raw.Transport, p.Raw.ConnectionID, p.Raw.Endpoint, p.Hex))
	}
	return b.String()
}

func (m *packetTableModel) setPaused(paused bool) {
	if m.paused == paused {
		return
	}
	m.paused = paused
	if !paused && m.pending {
		m.refilter(m.keyword, m.direction, m.since)
	}
}

func (m *packetTableModel) clear() {
	m.all = nil
	m.visible = nil
	m.pending = false
	m.PublishRowsReset()
}

