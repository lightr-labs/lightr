package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type Provider struct {
	ID          string `json:"id"`
	OrgID       string `json:"org_id,omitempty"`
	Kind        string `json:"kind"`   // git, registry, storage, notify, dns
	Driver      string `json:"driver"` // github_app, github_pat, gitlab, bitbucket, ssh, docker, r2, s3, minio, b2, discord, slack, telegram, email, webhook, cloudflare
	Name        string `json:"name"`
	ConfigEnc   string `json:"-"`
	ConfigPlain string `json:"-"`
	Encrypted   bool   `json:"encrypted"`
	EventsJSON  string `json:"events_json"` // hydrated from provider_events
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

const providerCols = `id, org_id, kind, driver, name, config_enc, config_plain, encrypted, enabled, created_at, updated_at`

func scanProvider(sc interface{ Scan(...any) error }) (*Provider, error) {
	var p Provider
	var orgID, enc, plain sql.NullString
	var isEnc, enabled int
	if err := sc.Scan(&p.ID, &orgID, &p.Kind, &p.Driver, &p.Name, &enc, &plain, &isEnc, &enabled, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.OrgID = orgID.String
	p.ConfigEnc = enc.String
	p.ConfigPlain = plain.String
	p.Encrypted = isEnc != 0
	p.Enabled = enabled != 0
	p.EventsJSON = "[]"
	return &p, nil
}

func (d *DB) hydrateProviderEvents(ctx context.Context, p *Provider) {
	rows, err := d.sql.QueryContext(ctx, `SELECT event_type FROM provider_events WHERE provider_id = ? ORDER BY event_type ASC`, p.ID)
	if err != nil {
		p.EventsJSON = "[]"
		return
	}
	defer rows.Close()
	var evs []string
	for rows.Next() {
		var e string
		if rows.Scan(&e) == nil && e != "" {
			evs = append(evs, e)
		}
	}
	if len(evs) == 0 {
		p.EventsJSON = "[]"
		return
	}
	b, _ := json.Marshal(evs)
	p.EventsJSON = string(b)
}

func parseEventsList(raw string) []string {
	var evs []string
	if raw == "" || raw == "[]" {
		return nil
	}
	_ = json.Unmarshal([]byte(raw), &evs)
	return evs
}

func (d *DB) CreateProvider(ctx context.Context, p *Provider) error {
	now := NowUTC()
	if p.CreatedAt == "" {
		p.CreatedAt = now
	}
	if p.UpdatedAt == "" {
		p.UpdatedAt = now
	}
	evs := parseEventsList(p.EventsJSON)
	return d.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO providers (`+providerCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.ID, nullString(p.OrgID), p.Kind, p.Driver, p.Name, nullString(p.ConfigEnc), nullString(p.ConfigPlain),
			boolToInt(p.Encrypted), boolToInt(p.Enabled), p.CreatedAt, p.UpdatedAt,
		); err != nil {
			return fmt.Errorf("create provider: %w", err)
		}
		for _, e := range evs {
			e = strings.TrimSpace(e)
			if e == "" {
				continue
			}
			if _, err := conn.ExecContext(ctx, `INSERT OR IGNORE INTO provider_events (provider_id, event_type) VALUES (?, ?)`, p.ID, e); err != nil {
				return err
			}
		}
		return nil
	})
}

func (d *DB) GetProvider(ctx context.Context, id string) (*Provider, error) {
	row := d.sql.QueryRowContext(ctx, `SELECT `+providerCols+` FROM providers WHERE id = ?`, id)
	p, err := scanProvider(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.hydrateProviderEvents(ctx, p)
	return p, nil
}

func (d *DB) ListProviders(ctx context.Context, kind string) ([]Provider, error) {
	return d.ListOrgProviders(ctx, "", kind)
}

func (d *DB) ListOrgProviders(ctx context.Context, orgID, kind string) ([]Provider, error) {
	q := `SELECT ` + providerCols + ` FROM providers WHERE 1=1`
	var args []any
	if orgID != "" {
		q += ` AND org_id = ?`
		args = append(args, orgID)
	}
	if kind != "" {
		q += ` AND kind = ?`
		args = append(args, kind)
	}
	q += ` ORDER BY created_at DESC, id ASC`
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Provider{}
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		d.hydrateProviderEvents(ctx, &out[i])
	}
	return out, nil
}

func (d *DB) UpdateProvider(ctx context.Context, p *Provider) error {
	p.UpdatedAt = NowUTC()
	evs := parseEventsList(p.EventsJSON)
	return d.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, `
			UPDATE providers SET kind = ?, driver = ?, name = ?, config_enc = ?, config_plain = ?,
			       encrypted = ?, enabled = ?, updated_at = ? WHERE id = ?`,
			p.Kind, p.Driver, p.Name, nullString(p.ConfigEnc), nullString(p.ConfigPlain),
			boolToInt(p.Encrypted), boolToInt(p.Enabled), p.UpdatedAt, p.ID,
		)
		if err != nil {
			return err
		}
		if err := checkAffected(res, "update provider"); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM provider_events WHERE provider_id = ?`, p.ID); err != nil {
			return err
		}
		for _, e := range evs {
			e = strings.TrimSpace(e)
			if e == "" {
				continue
			}
			if _, err := conn.ExecContext(ctx, `INSERT OR IGNORE INTO provider_events (provider_id, event_type) VALUES (?, ?)`, p.ID, e); err != nil {
				return err
			}
		}
		return nil
	})
}

func (d *DB) DeleteProvider(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM providers WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete provider")
}
