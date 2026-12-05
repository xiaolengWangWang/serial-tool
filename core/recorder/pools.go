package recorder

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
)

type Profile string

const (
	ProfileDesktop   Profile = "desktop"
	ProfileWebServer Profile = "web_server"
)

type Pools struct {
	writeDB *sql.DB
	readDB  *sql.DB

	mu     sync.RWMutex
	closed bool
}

func init() {
	// DSN pragmas are fixed by this package; reject accidental multi-statement values.
	sqlite.StrictPragmas(true)
}

// OpenPools creates a single-connection writer and a bounded read-only pool.
// The database is migrated and both pools are pinged before the handle is returned.
func OpenPools(ctx context.Context, path string, profile Profile) (*Pools, error) {
	if profile != ProfileDesktop && profile != ProfileWebServer {
		return nil, fmt.Errorf("unsupported SQLite pool profile %q", profile)
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, err
	}

	writePragmas := []string{
		"busy_timeout(5000)",
		"foreign_keys(1)",
		"synchronous(NORMAL)",
		"cache_size(-16000)",
		"temp_store(MEMORY)",
	}
	readPragmas := []string{
		"busy_timeout(5000)",
		"query_only(1)",
		"cache_size(-8000)",
		"temp_store(MEMORY)",
	}
	if runtime.GOOS == "windows" {
		writePragmas = append(writePragmas, "mmap_size(0)")
		readPragmas = append(readPragmas, "mmap_size(0)")
	}

	writeDB, err := sql.Open("sqlite", sqliteDSN(absPath, false, writePragmas...))
	if err != nil {
		return nil, fmt.Errorf("open SQLite writer: %w", err)
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)
	writeDB.SetConnMaxIdleTime(0)
	writeDB.SetConnMaxLifetime(0)

	if err := Migrate(ctx, writeDB); err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("initialize SQLite writer: %w", err)
	}

	maxOpen, maxIdle, idleTime := poolLimits(profile)
	readDB, err := sql.Open("sqlite", sqliteDSN(absPath, true, readPragmas...))
	if err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("open SQLite read pool: %w", err)
	}
	readDB.SetMaxOpenConns(maxOpen)
	readDB.SetMaxIdleConns(maxIdle)
	readDB.SetConnMaxIdleTime(idleTime)
	readDB.SetConnMaxLifetime(0)

	pools := &Pools{writeDB: writeDB, readDB: readDB}
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := writeDB.PingContext(pingCtx); err != nil {
		_ = pools.Close()
		return nil, fmt.Errorf("ping SQLite writer: %w", err)
	}
	if err := readDB.PingContext(pingCtx); err != nil {
		_ = pools.Close()
		return nil, fmt.Errorf("ping SQLite read pool: %w", err)
	}
	return pools, nil
}

func poolLimits(profile Profile) (maxOpen, maxIdle int, idleTime time.Duration) {
	cpu := max(1, runtime.NumCPU())
	switch profile {
	case ProfileWebServer:
		maxOpen = min(8, cpu)
		maxIdle = min(4, maxOpen)
		idleTime = 3 * time.Minute
	default:
		maxOpen = min(4, cpu)
		maxIdle = min(2, maxOpen)
		idleTime = 5 * time.Minute
	}
	return
}

func sqliteDSN(path string, readOnly bool, pragmas ...string) string {
	normalized := strings.ReplaceAll(path, "\\", "/")
	if len(normalized) >= 2 && normalized[1] == ':' {
		normalized = "/" + normalized
	}
	query := url.Values{}
	if readOnly {
		query.Set("mode", "ro")
	}
	for _, pragma := range pragmas {
		query.Add("_pragma", pragma)
	}
	return (&url.URL{Scheme: "file", Path: normalized, RawQuery: query.Encode()}).String()
}

// WithRead holds the volume read lock until the callback returns and its
// transaction is rolled back. Rows must be consumed and closed inside fn.
func (p *Pools) WithRead(ctx context.Context, fn func(*sql.Tx) error) error {
	if p == nil || fn == nil {
		return errors.New("SQLite read callback is unavailable")
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed || p.readDB == nil {
		return errors.New("SQLite pools are closed")
	}
	readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := p.readDB.BeginTx(readCtx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	callbackErr := fn(tx)
	rollbackErr := tx.Rollback()
	if errors.Is(rollbackErr, sql.ErrTxDone) {
		rollbackErr = nil
	}
	return errors.Join(callbackErr, rollbackErr)
}

// WithWrite commits only after the callback succeeds. A callback error always
// rolls the whole transaction back.
func (p *Pools) WithWrite(ctx context.Context, fn func(*sql.Tx) error) error {
	if p == nil || fn == nil {
		return errors.New("SQLite write callback is unavailable")
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed || p.writeDB == nil {
		return errors.New("SQLite pools are closed")
	}
	tx, err := p.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		rollbackErr := tx.Rollback()
		if errors.Is(rollbackErr, sql.ErrTxDone) {
			rollbackErr = nil
		}
		return errors.Join(err, rollbackErr)
	}
	return tx.Commit()
}

func (p *Pools) Stats() (write, read sql.DBStats) {
	if p == nil {
		return write, read
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.writeDB != nil {
		write = p.writeDB.Stats()
	}
	if p.readDB != nil {
		read = p.readDB.Stats()
	}
	return
}

func (p *Pools) Close() error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	var closeErr error
	if p.readDB != nil {
		closeErr = errors.Join(closeErr, p.readDB.Close())
		p.readDB = nil
	}
	if p.writeDB != nil {
		closeErr = errors.Join(closeErr, p.writeDB.Close())
		p.writeDB = nil
	}
	return closeErr
}
