package core

import (
	"sync/atomic"
	"testing"
)

func TestAuditStaleSendDoesNotEnterReplacementSession(t *testing.T){
	e:=&Engine{epoch:2,idPrefix:"test"}
	callbacks:=0
	e.SetOnPacket(func(Packet){callbacks++})
	p:=e.newPacketAt(1,"TX","TCP","old","127.0.0.1:502","发送","network",[]byte{1})
	e.storeSentPacket(p)
	if callbacks!=0||atomic.LoadUint64(&e.txCount)!=0{t.Fatal("stale send entered new session")}
	if p.SessionKey!="test-1"{t.Fatal("original session identity lost")}
	if e.udpPeerForEpoch(1,"127.0.0.1:502","local")!=nil||len(e.udpPeers)!=0{t.Fatal("stale UDP peer added")}
	p=e.newPacketAt(2,"TX","TCP","new","127.0.0.1:502","发送","network",[]byte{2})
	e.storeSentPacket(p)
	if callbacks!=1||atomic.LoadUint64(&e.txCount)!=1{t.Fatal("current send not recorded")}
}
