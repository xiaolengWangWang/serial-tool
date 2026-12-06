package core

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestContextMutexTryLock(t *testing.T) {
	var mutex contextMutex
	if !mutex.TryLock() {
		t.Fatal("TryLock should acquire an available mutex")
	}
	if mutex.TryLock() {
		t.Fatal("TryLock should fail while the mutex is held")
	}

	result := make(chan bool, 1)
	go func() {
		result <- mutex.TryLock()
	}()
	select {
	case acquired := <-result:
		if acquired {
			t.Fatal("concurrent TryLock unexpectedly acquired a held mutex")
		}
	case <-time.After(time.Second):
		t.Fatal("TryLock blocked instead of returning immediately")
	}

	mutex.Unlock()
	if !mutex.TryLock() {
		t.Fatal("TryLock should acquire the mutex after Unlock")
	}
	mutex.Unlock()
}

func TestContextMutexLockContextCancellationPreservesToken(t *testing.T) {
	var mutex contextMutex
	mutex.Lock()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := mutex.LockContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("LockContext error = %v, want context.Canceled", err)
	}
	mutex.Unlock()

	if !mutex.TryLock() {
		t.Fatal("canceled LockContext consumed the mutex token")
	}
	mutex.Unlock()
}
