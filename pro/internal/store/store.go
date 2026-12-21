// Package store owns sentient's SQLite database: schema, migrations and the
// write paths used by sentientd. Only sentientd opens the database; everything
// else goes through the local API.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, registers "sqlite"
)

// DBFileName is the database file inside the data directory.
const DBFileName = "sentient.db"

// Store is an open sentient database.
type Store struct {
	DB *sql.DB
	// Read is a separate set of read-only connections for the API and the web
	// pages. DB has one connection that the ingester, the collector and the
	// merge hold for minutes at a time; a page that had to wait for it timed out
	// after 10 seconds. In WAL mode readers run beside the writer, so these
	// never wait for it.
	Read *sql.DB
	// MigratedFrom is the schema version the file was at when it was opened
	// (0 for a new database); it equals SchemaVersion() when nothing was applied.
	MigratedFrom int
}

// Open opens (creating if needed) the database in dataDir, enables WAL mode
// and applies any pending migrations.
func Open(ctx context.Context, dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	return OpenPath(ctx, filepath.Join(dataDir, DBFileName))
}

// OpenPath opens the database file at path.
func OpenPath(ctx context.Context, path string) (*Store, error) {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(10000)")
	q.Add("_pragma", "foreign_keys(ON)")
	q.Add("_pragma", "synchronous(NORMAL)")
	// Every transaction we begin writes. Take the write lock at BEGIN: a
	// deferred transaction that reads and then writes is refused at once with
	// SQLITE_BUSY if another writer committed in between (the single
	// connection below prevents that inside the daemon; this covers another
	// process holding the database open).
	q.Add("_txlock", "immediate")
	dsn := "file:" + path + "?" + q.Encode()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// One connection: the ingester, the kernel collector, the API and the
	// monitor all share it, so their reads and writes queue in order instead
	// of colliding. Never run a query on Store.DB while a Tx or an open Rows is
	// held in the same goroutine: it would wait for the connection forever.
	db.SetMaxOpenConns(1)
	s := &Store{DB: db}
	if err := s.Migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	// The file holds raw agent transcripts: keep it private.
	_ = os.Chmod(path, 0o600)
	// The reader opens after the migrations, so it never sees a half-made schema.
	rq := url.Values{}
	rq.Add("_pragma", "busy_timeout(10000)")
	rq.Add("_pragma", "query_only(ON)")
	rq.Add("_pragma", "cache_size(-8000)") // 8 MB each: the box has 2 GB
	rdb, err := sql.Open("sqlite", "file:"+path+"?"+rq.Encode())
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s for reading: %w", path, err)
	}
	rdb.SetMaxOpenConns(readConns)
	s.Read = rdb
	return s, nil
}

// readConns is how many pages may read at once.
const readConns = 4

// Close closes the database.
func (s *Store) Close() error {
	err := s.Read.Close()
	if e := s.DB.Close(); err == nil {
		err = e
	}
	return err
}

// ChainHash computes a raw record's hash: it covers the previous record's
// hash, so editing or deleting any earlier record breaks the chain.
func ChainHash(prevHash, ts, sourceFile, record string) string {
	h := sha256.New()
	for _, part := range []string{prevHash, ts, sourceFile, record} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
