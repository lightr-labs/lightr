package core

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var embeddedMigrations embed.FS

func migID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func splitGooseSQL(raw string) (up, down string) {
	parts := strings.SplitN(raw, "-- +goose Down", 2)
	up = parts[0]
	if len(parts) == 2 {
		down = parts[1]
	}
	return up, down
}

// migrate loads the canonical baseline and any subsequent numbered embedded migrations in order.
func migrate(ctx context.Context, sqlDB *sql.DB) error {
	sub, err := fs.Sub(embeddedMigrations, "migrations")
	if err != nil {
		return fmt.Errorf("load embedded migrations: %w", err)
	}
	entries, err := fs.ReadDir(sub, ".")
	if err != nil {
		return fmt.Errorf("list embedded migrations: %w", err)
	}
	type item struct {
		ver  int64
		name string
	}
	var items []item
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		base := strings.TrimSuffix(e.Name(), ".sql")
		if idx := strings.IndexByte(base, '_'); idx > 0 {
			base = base[:idx]
		}
		ver, pErr := strconv.ParseInt(base, 10, 64)
		if pErr != nil || ver <= 0 {
			return fmt.Errorf("invalid migration filename %q", e.Name())
		}
		items = append(items, item{ver: ver, name: e.Name()})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ver < items[j].ver })

	migs := make([]*goose.Migration, 0, len(items))
	for _, it := range items {
		raw, rErr := fs.ReadFile(sub, it.name)
		if rErr != nil {
			return fmt.Errorf("read migration %s: %w", it.name, rErr)
		}
		upSQL, downSQL := splitGooseSQL(string(raw))
		migs = append(migs, goose.NewGoMigration(it.ver,
			&goose.GoFunc{RunTx: func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, upSQL)
				return err
			}},
			&goose.GoFunc{RunTx: func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, downSQL)
				return err
			}},
		))
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, sqlDB, nil, goose.WithGoMigrations(migs...))
	if err != nil {
		return fmt.Errorf("init migration provider: %w", err)
	}
	if _, err := sqlDB.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`); err != nil {
		return fmt.Errorf("disable foreign_keys for migration: %w", err)
	}
	_, upErr := provider.Up(ctx)
	_, fkErr := sqlDB.ExecContext(ctx, `PRAGMA foreign_keys = ON;`)
	if upErr != nil {
		return fmt.Errorf("apply migrations: %w", upErr)
	}
	if fkErr != nil {
		return fmt.Errorf("enable foreign_keys: %w", fkErr)
	}
	return nil
}
