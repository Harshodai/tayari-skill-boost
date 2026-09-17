package database

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // Import pgx driver
)

// DB wraps the sql.DB connection
type DB struct {
	Conn *sql.DB
}

// NewDB creates a new database connection
func NewDB(dsn string) (*DB, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}

	// database/sql defaults to an unbounded open-connection count (and only 2
	// idle), so a traffic spike degrades into unbounded Postgres connection
	// growth instead of requests queuing predictably at a known limit. The Go
	// gateway is a thin auth/routing layer in front of the Python AI engine,
	// not a heavy DB consumer, so these are deliberately modest starting
	// values, not a load-tested ceiling.
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	// Wait for DB to be ready
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer pingCancel()

	if err := db.PingContext(pingCtx); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	log.Println("Connected to PostgreSQL successfully")
	dbInst := &DB{Conn: db}
	migCtx, migCancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer migCancel()
	if err := dbInst.RunMigrations(migCtx); err != nil {
		return nil, fmt.Errorf("failed to run database migrations: %w", err)
	}
	return dbInst, nil
}

// RunMigrations executes one-time database schema migrations during deployment.
func (db *DB) RunMigrations(ctx context.Context) error {
	migrations := []string{
		`DO $$
		BEGIN
			IF EXISTS (
				SELECT 1 FROM information_schema.tables 
				WHERE table_schema = 'public' AND table_name = 'applications'
			) THEN
				UPDATE applications SET stage = status WHERE stage IS NULL;
			END IF;
		END $$;`,
	}
	for _, m := range migrations {
		if _, err := db.Conn.ExecContext(ctx, m); err != nil {
			return fmt.Errorf("migration failed (%s): %w", m, err)
		}
	}
	return nil
}

// Close closes the database connection
func (db *DB) Close() error {
	return db.Conn.Close()
}

// WithTenantTx executes fn within a transaction where request.jwt.claim.sub is set to userID.
func (db *DB) WithTenantTx(ctx context.Context, userID string, fn func(tx *sql.Tx) error) error {
	if userID == "" || isSyntheticIdentity(userID) {
		return fmt.Errorf("valid tenant userID required")
	}
	tx, err := db.Conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Set local session claim for RLS compatibility (is_local = true)
	if _, err := tx.ExecContext(ctx, "SELECT set_config('request.jwt.claim.sub', $1, true)", userID); err != nil {
		return fmt.Errorf("failed to set tenant claim: %w", err)
	}

	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func isSyntheticIdentity(id string) bool {
	switch id {
	case "default_user", "candidate", "unknown", "anonymous", "system":
		return true
	default:
		return false
	}
}
