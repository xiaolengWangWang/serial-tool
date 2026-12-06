package core

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const multiprocessTestDir = "COMMBOX_TEST_MULTIPROCESS_DIR"

func TestEngineStoreSubprocess(t *testing.T) {
	dir := os.Getenv(multiprocessTestDir)
	if dir == "" {
		return
	}
	store, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Put reattachment on the recorder batch path while the child is idle.
	close(store.rotationStop)
	<-store.rotationLoopDone
	store.SetCaptureKey("child")
	if err := store.StartSession(string(ModeTCPClient), "child-target", ""); err != nil {
		t.Fatal(err)
	}
	background, err := store.NewSession("虚拟串口", "child-background", "")
	if err != nil {
		t.Fatal(err)
	}
	waitEngineStoreRecorderIdle(t, store)
	fmt.Println("ready")
	if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 101; i++ {
		if err := store.Record(Packet{SessionKey: "child", Direction: "RX", Data: []byte{1}}); err != nil {
			t.Fatal(err)
		}
		if err := store.ReceivedForSession(background, "接收", []byte{2}); err != nil {
			t.Fatal(err)
		}
	}
	waitEngineStoreRecorderIdle(t, store)
	fmt.Println("committed")
	// The parent kills this process with both sessions still open.
	_, _ = bufio.NewReader(os.Stdin).ReadByte()
}

func TestEngineStoreMultiprocessRotationAndCrash(t *testing.T) {
	dir := t.TempDir()
	parent, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := parent.Close(); err != nil {
			t.Error(err)
		}
	})
	parent.SetCaptureKey("parent")
	if err := parent.StartSession(string(ModeTCPClient), "parent-target", ""); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestEngineStoreSubprocess$")
	cmd.Env = append(os.Environ(), multiprocessTestDir+"="+dir)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reaped := false
	defer func() {
		if !reaped {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	child := bufio.NewScanner(stdout)
	expect := func(message string) {
		t.Helper()
		for child.Scan() {
			if child.Text() == message {
				return
			}
			t.Logf("child: %s", child.Text())
		}
		t.Fatalf("child did not report %q: %v", message, child.Err())
	}
	expect("ready")

	assertState := func(store *EngineStore, target, want string) {
		t.Helper()
		if _, err := store.RecentSessions(10); err != nil {
			t.Fatal(err)
		}
		store.mu.RLock()
		snapshots, err := store.db.SessionSnapshots(ctx)
		store.mu.RUnlock()
		if err != nil {
			t.Fatal(err)
		}
		for _, snapshot := range snapshots {
			if snapshot.Session.Target == target && snapshot.State == want {
				return
			}
		}
		t.Fatalf("expected %s to be %s, snapshots: %+v", target, want, snapshots)
	}
	assertState(parent, "parent-target", "OPEN")
	assertState(parent, "child-target", "OPEN")
	if err := parent.Record(Packet{SessionKey: "child", Direction: "RX"}); err == nil {
		t.Fatal("parent accepted an event for the child's session")
	}

	// A process may die while building its unpublished successor even while
	// other instances stay live. The next rotation must recover that candidate.
	pending := filepath.Join(dir, "commbox-volume-v2-000002.sqlite3.pending")
	if err := os.WriteFile(pending, []byte("interrupted candidate"), 0o600); err != nil {
		t.Fatal(err)
	}
	parent.SetVolumeLimit(1 << 20)
	start := time.Now().Add(-time.Second).UTC()
	if err := parent.Record(Packet{SessionKey: "parent", Direction: "TX", Data: make([]byte, 2<<20)}); err != nil {
		t.Fatal(err)
	}
	waitVolumeSequence(t, parent, 2)
	if _, err := fmt.Fprintln(stdin, "write"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 101; i++ {
		if err := parent.Record(Packet{SessionKey: "parent", Direction: "RX", Data: []byte{3}}); err != nil {
			t.Fatal(err)
		}
	}
	expect("committed")
	waitEngineStoreRecorderIdle(t, parent)

	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	reaped = true
	// An interrupted instance with no session row can also leave a lease file.
	staleLease := filepath.Join(dir, storeLeaseDir, "ffffffffffffffffffffffffffffffff")
	if err := os.WriteFile(staleLease, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenEngineStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, err := os.Stat(staleLease); !os.IsNotExist(err) {
		t.Fatalf("stale lease was retained: %v", err)
	}
	assertState(reopened, "parent-target", "OPEN")
	assertState(reopened, "child-target", "INTERRUPTED")
	assertState(reopened, "child-background", "INTERRUPTED")

	names, err := ListAnalysisDatabases(dir)
	if err != nil {
		t.Fatal(err)
	}
	report, err := AnalyzeDatabases(dir, names, start.Format(time.RFC3339Nano), time.Now().UTC().Format(time.RFC3339Nano), "RX", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report, "数据库分卷：2 个") || !strings.Contains(report, "筛选总计：303 条") {
		t.Fatal(report)
	}
}
