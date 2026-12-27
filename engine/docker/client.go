package docker

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/moby/moby/client"
)

// Client wraps the Moby/Docker Engine v29+ SDK with lightr isolation guardrails.
type Client struct {
	cli           *client.Client
	mu            sync.Mutex
	intentional   map[string]time.Time
	bindRoots     []string
	allowedOrigin string
}

// SetBindRoots configures canonical allowed host bind-mount root directories.
func (c *Client) SetBindRoots(roots []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, 0, len(roots))
	for _, r := range roots {
		if r != "" {
			out = append(out, r)
		}
	}
	c.bindRoots = out
}

// SetAllowedOrigin configures the strict frontend Origin allowed for WebSocket exec/console sessions.
func (c *Client) SetAllowedOrigin(origin string) {
	c.mu.Lock()
	c.allowedOrigin = origin
	c.mu.Unlock()
}

func NewClient() (*Client, error) {
	cli, err := client.New(client.FromEnv)
	if err != nil {
		return nil, fmt.Errorf("init docker client: %w", err)
	}
	return &Client{cli: cli, intentional: make(map[string]time.Time)}, nil
}

func (c *Client) Raw() *client.Client { return c.cli }

func (c *Client) Close() error {
	if c == nil || c.cli == nil {
		return nil
	}
	return c.cli.Close()
}

func (c *Client) Ping(ctx context.Context) error {
	_, err := c.cli.Ping(ctx, client.PingOptions{})
	return err
}

func (c *Client) sweepIntentionalLocked(now time.Time) {
	for id, exp := range c.intentional {
		if now.After(exp) {
			delete(c.intentional, id)
		}
	}
}

func (c *Client) MarkIntentional(containerID string) {
	now := time.Now()
	c.mu.Lock()
	c.sweepIntentionalLocked(now)
	c.intentional[containerID] = now.Add(2 * time.Minute)
	c.mu.Unlock()
}

func (c *Client) isIntentional(containerID string) bool {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweepIntentionalLocked(now)
	exp, ok := c.intentional[containerID]
	if !ok {
		return false
	}
	if now.After(exp) {
		delete(c.intentional, containerID)
		return false
	}
	return true
}
