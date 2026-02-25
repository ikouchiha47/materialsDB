package db

import (
	"database/sql"
	"fmt"
	"runtime"

	_ "modernc.org/sqlite"
)

// Pool is a channel-based pool of read-only SQLite connections.
// Each connection has WAL pragmas applied for sub-millisecond reads.
type Pool struct {
	conns chan *sql.DB
	size  int
}

// NewPool opens N read-only SQLite connections with BigBinary pragmas.
// N defaults to GOMAXPROCS if poolSize <= 0.
func NewPool(dbPath string, poolSize int) (*Pool, error) {
	if poolSize <= 0 {
		poolSize = runtime.GOMAXPROCS(0)
	}
	if poolSize < 2 {
		poolSize = 2
	}

	// WAL mode requires a writable connection to enable.
	// Open one rw connection, set WAL, then close it before opening ro pool.
	if err := enableWAL(dbPath); err != nil {
		return nil, fmt.Errorf("enabling WAL: %w", err)
	}

	p := &Pool{
		conns: make(chan *sql.DB, poolSize),
		size:  poolSize,
	}

	for i := 0; i < poolSize; i++ {
		conn, err := openReadOnly(dbPath)
		if err != nil {
			p.Close()
			return nil, fmt.Errorf("opening connection %d: %w", i, err)
		}
		p.conns <- conn
	}
	return p, nil
}

// Get borrows a connection from the pool (blocks if empty).
func (p *Pool) Get() *sql.DB {
	return <-p.conns
}

// Put returns a connection to the pool.
func (p *Pool) Put(conn *sql.DB) {
	p.conns <- conn
}

// Close closes all connections in the pool.
func (p *Pool) Close() {
	for {
		select {
		case conn := <-p.conns:
			conn.Close()
		default:
			return
		}
	}
}

// enableWAL opens a writable connection to set WAL journal mode, then closes it.
func enableWAL(dbPath string) error {
	conn, err := sql.Open("sqlite", fmt.Sprintf("file:%s", dbPath))
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)

	_, err = conn.Exec("PRAGMA journal_mode = WAL")
	if err != nil {
		return fmt.Errorf("set WAL: %w", err)
	}
	return nil
}

func openReadOnly(dbPath string) (*sql.DB, error) {
	dsn := fmt.Sprintf("file:%s?mode=ro", dbPath)
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)

	// Read-only pragmas (WAL already enabled by enableWAL)
	pragmas := []string{
		"PRAGMA synchronous = NORMAL",
		"PRAGMA journal_size_limit = 67108864",
		"PRAGMA cache_size = 2000",
		"PRAGMA mmap_size = 1073741824",
		"PRAGMA temp_store = MEMORY",
		"PRAGMA query_only = ON",
	}
	for _, p := range pragmas {
		if _, err := conn.Exec(p); err != nil {
			conn.Close()
			return nil, fmt.Errorf("pragma %q: %w", p, err)
		}
	}

	// Warm the connection: exercise indexes and mmap pages (avoid full scans)
	warmupQueries := []string{
		"SELECT 1 FROM materials WHERE material_id = 'mp-149' LIMIT 1",
		"SELECT 1 FROM materials WHERE formula = 'Si' LIMIT 1",
		"SELECT 1 FROM materials WHERE bandgap >= 1.0 LIMIT 1",
		"SELECT 1 FROM material_tasks WHERE material_id = 'mp-149' LIMIT 1",
	}
	for _, q := range warmupQueries {
		rows, err := conn.Query(q)
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("warmup query %q: %w", q, err)
		}
		rows.Close()
	}

	return conn, nil
}
