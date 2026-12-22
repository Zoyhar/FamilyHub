package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrInUse means another process has the database open.
var ErrInUse = errors.New("the database is in use: stop FamilyHub first")

// openPlain opens an existing database file as it is, without upgrading it.
func openPlain(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err // SQLite would create it
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// SnapshotFile writes a consistent copy of the database at path to target, which must not exist.
// It has its own connection: the running app keeps reading and writing meanwhile.
func SnapshotFile(ctx context.Context, path, target string) error {
	db, err := openPlain(path)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `VACUUM INTO ?`, target)
	return err
}

// CheckFile reads the whole database at path and fails when it is damaged or not FamilyHub's.
func CheckFile(ctx context.Context, path string) error {
	db, err := openPlain(path)
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check(1)`).Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("damaged database: %s", result)
	}
	var version int
	return db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&version)
}

// NeedsUpgrade reports whether Open would change the structure of the database at path.
func NeedsUpgrade(ctx context.Context, path string) (bool, error) {
	db, err := openPlain(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer db.Close()
	migrations, err := listMigrations()
	if err != nil {
		return false, err
	}
	var version int
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version); err != nil {
		return false, err
	}
	return version < migrations[len(migrations)-1].version, nil
}

// CheckUnused returns ErrInUse while another process has the database open. Other errors mean it can't be read.
func CheckUnused(ctx context.Context, path string) error {
	db, err := openPlain(path)
	if err != nil {
		return err
	}
	defer db.Close()
	// Leaving WAL mode needs the database to oneself; Open turns it on again.
	var mode string
	err = db.QueryRowContext(ctx, `PRAGMA journal_mode = DELETE`).Scan(&mode)
	var dbErr *sqlite.Error
	if errors.As(err, &dbErr) && dbErr.Code()&0xff == sqlite3.SQLITE_BUSY {
		return ErrInUse
	}
	return err
}

// PhotoIDs returns the ids of all photos the database knows.
func (s *Store) PhotoIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := refs(ctx, s.db, `SELECT id, '' FROM photos`)
	out := make(map[string]bool, len(rows))
	for _, r := range rows {
		out[r.ID] = true
	}
	return out, err
}

// ForgetDevices makes every device fetch everything again. After a restore they hold versions this database
// hasn't reached yet, and would take its next changes for ones they already have.
func (s *Store) ForgetDevices(ctx context.Context) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		// The clock always leads the counter, also when the same backup is restored twice.
		if _, err := tx.ExecContext(ctx, `UPDATE sync_counter SET value = MAX(value + 1, ?)`, s.now().Unix()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE lists SET version = (SELECT value FROM sync_counter)`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO visibility_epochs (user_id, version)
			SELECT id, (SELECT value FROM sync_counter) FROM users WHERE true
			ON CONFLICT (user_id) DO UPDATE SET version = excluded.version`)
		return err
	})
}
