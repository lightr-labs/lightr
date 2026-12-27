package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const LocalNodeID = "0000000000000001"

type Node struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Hostname   string `json:"hostname"`
	Local      bool   `json:"local"`
	TokenEnc   string `json:"-"`
	Status     string `json:"status"` // online | offline | provisioning | error
	Version    string `json:"version,omitempty"`
	OSInfo     string `json:"os_info,omitempty"`
	CPUCores   int    `json:"cpu_cores"`
	MemTotal   int64  `json:"mem_total"`
	DiskTotal  int64  `json:"disk_total"`
	LastSeenAt string `json:"last_seen_at,omitempty"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

const nodeCols = `id, name, hostname, local, token_enc, status, version, os_info, cpu_cores, mem_total, disk_total, last_seen_at, created_at, updated_at`

func scanNode(sc interface{ Scan(...any) error }) (*Node, error) {
	var n Node
	var local int
	if err := sc.Scan(
		&n.ID, &n.Name, &n.Hostname, &local, &n.TokenEnc, &n.Status,
		&n.Version, &n.OSInfo, &n.CPUCores, &n.MemTotal, &n.DiskTotal,
		&n.LastSeenAt, &n.CreatedAt, &n.UpdatedAt,
	); err != nil {
		return nil, err
	}
	n.Local = local != 0
	return &n, nil
}

func (d *DB) CreateNode(ctx context.Context, n *Node) error {
	now := NowUTC()
	n.Hostname = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n.Hostname)), ".")
	if n.CreatedAt == "" {
		n.CreatedAt = now
	}
	if n.UpdatedAt == "" {
		n.UpdatedAt = now
	}
	if n.Status == "" {
		n.Status = "offline"
	}
	_, err := d.sql.ExecContext(ctx, `INSERT INTO nodes (`+nodeCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, n.Name, n.Hostname, boolToInt(n.Local), n.TokenEnc, n.Status,
		n.Version, n.OSInfo, n.CPUCores, n.MemTotal, n.DiskTotal, n.LastSeenAt,
		n.CreatedAt, n.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create node: %w", err)
	}
	return nil
}

func (d *DB) GetNode(ctx context.Context, id string) (*Node, error) {
	n, err := scanNode(d.sql.QueryRowContext(ctx, `SELECT `+nodeCols+` FROM nodes WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return n, err
}

func (d *DB) ListNodes(ctx context.Context) ([]Node, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+nodeCols+` FROM nodes ORDER BY local DESC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Node{}
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *n)
	}
	return out, rows.Err()
}

func (d *DB) UpdateNode(ctx context.Context, n *Node) error {
	n.UpdatedAt = NowUTC()
	res, err := d.sql.ExecContext(ctx, `
		UPDATE nodes SET name = ?, hostname = ?, token_enc = ?, status = ?,
		       version = ?, os_info = ?, cpu_cores = ?, mem_total = ?, disk_total = ?,
		       last_seen_at = ?, updated_at = ?
		WHERE id = ?`,
		n.Name, n.Hostname, n.TokenEnc, n.Status,
		n.Version, n.OSInfo, n.CPUCores, n.MemTotal, n.DiskTotal,
		n.LastSeenAt, n.UpdatedAt, n.ID,
	)
	if err != nil {
		return err
	}
	return checkAffected(res, "update node")
}

func (d *DB) DeleteNode(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete node")
}

func (d *DB) CountServicesOnNode(ctx context.Context, nodeID string) (int, error) {
	var n int
	err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM services WHERE node_id = ?`, nodeID).Scan(&n)
	return n, err
}
