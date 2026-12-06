//go:build windows

package main

import (
	"strings"
	"testing"
	"time"

	"serial-tool/core"
)

func TestPacketSnapshotPreservesMetadataAndBytes(t *testing.T) {
	raw := core.Packet{ID: "packet-1", Timestamp: time.Unix(123, 456000000), Direction: "RX", Transport: "TCP", ConnectionID: "peer-1", Endpoint: "127.0.0.1:9000", Source: "source", Data: []byte{'A', 0, 255}}
	p := packetFromCore(raw)
	raw.Data[0] = 'Z'
	if p.Hex != "41 00 FF" || p.ASCII != "A.." || p.Raw.Data[0] != 'A' || p.Raw.ConnectionID != "peer-1" || !p.TS.Equal(raw.Timestamp) {
		t.Fatalf("lost capture metadata: %+v", p)
	}
}

func TestPacketFiltersKeepSourceAndTimeConstraints(t *testing.T) {
	m := new(packetTableModel)
	now := time.Now()
	m.refilter("peer-1", "RX", now.Add(-time.Minute))
	m.add(packetFromCore(core.Packet{Timestamp: now.Add(-2 * time.Minute), Direction: "RX", ConnectionID: "peer-1", Data: []byte{1}}), "peer-1", "RX")
	m.add(packetFromCore(core.Packet{Timestamp: now, Direction: "RX", ConnectionID: "peer-2", Data: []byte{2}}), "peer-1", "RX")
	m.add(packetFromCore(core.Packet{Timestamp: now, Direction: "RX", ConnectionID: "peer-1", Data: []byte{3}}), "peer-1", "RX")
	if m.RowCount() != 1 || m.visible[0].Hex != "03" {
		t.Fatalf("unexpected filtered rows: %+v", m.visible)
	}
	if !strings.Contains(m.exportText(), "peer-1") {
		t.Fatal("export lost connection identity")
	}
}

func TestPacketRetentionAndInvalidRows(t *testing.T) {
	m := new(packetTableModel)
	for i := 0; i < 10010; i++ {
		m.add(Packet{Direction: "RX", TS: time.Now()}, "", dirAll)
	}
	if len(m.all) > 10000 || len(m.visible) > len(m.all) {
		t.Fatalf("retention inconsistent: %d/%d", len(m.all), len(m.visible))
	}
	if m.Value(-1, 0) != "" || m.Value(m.RowCount(), 0) != "" {
		t.Fatal("invalid row access")
	}
}

func TestPacketDisplayPauseBuffersAndResumes(t *testing.T) {
	m := new(packetTableModel)
	now := time.Now()
	m.add(Packet{TS: now, Direction: "RX", Hex: "01"}, "", dirAll)
	m.setPaused(true)
	m.add(Packet{TS: now.Add(time.Millisecond), Direction: "RX", Hex: "02"}, "", dirAll)
	if len(m.all) != 2 || m.RowCount() != 1 {
		t.Fatalf("pause must keep capture data but freeze visible rows: all=%d visible=%d", len(m.all), m.RowCount())
	}
	m.refilter("02", dirAll, time.Time{})
	if m.RowCount() != 1 {
		t.Fatal("filtering while paused must not refresh the frozen display")
	}
	m.setPaused(false)
	if m.RowCount() != 1 || m.visible[0].Hex != "02" {
		t.Fatalf("resume must apply the latest filter and buffered data: %+v", m.visible)
	}
}

func TestPacketDisplayPauseKeepsRetentionBounded(t *testing.T) {
	m := new(packetTableModel)
	m.setPaused(true)
	for i := 0; i < 10010; i++ {
		m.add(Packet{Direction: "RX", TS: time.Now()}, "", dirAll)
	}
	if len(m.all) != 8000 || m.RowCount() != 0 {
		t.Fatalf("paused retention must stay bounded without refreshing: all=%d visible=%d", len(m.all), m.RowCount())
	}
	m.setPaused(false)
	if m.RowCount() != 8000 {
		t.Fatalf("resume should render retained packets: %d", m.RowCount())
	}
}
