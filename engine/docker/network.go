package docker

import (
	"context"
	"fmt"
	"strings"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// EdgeNetwork is the shared reverse-proxy bridge network used exclusively by HTTP-routed workloads.
// Databases are never attached to this network.
const EdgeNetwork = "lightr-edge"

// OrgNetwork returns the canonical isolated bridge network name for an organization.
// Every organization gets one dedicated private bridge network shared across its Projects (apps)
// and Databases, strictly isolated from all other organizations.
func OrgNetwork(orgID string) string {
	return "lightr_net_" + orgID
}

// ServiceExtraNetworks enforces strict zero-shared-DB-network isolation: HTTP workloads join
// lightr-edge, while databases remain strictly isolated inside their organization's private
// bridge network (lightr_net_<org_id>) and never join lightr-edge or any shared DB network.
func ServiceExtraNetworks(kind string, requested []string) []string {
	out := make([]string, 0, len(requested)+1)
	seen := map[string]bool{}
	for _, n := range requested {
		t := strings.TrimSpace(n)
		if t == "" || seen[t] {
			continue
		}
		if kind == "database" && (t == EdgeNetwork || t == "lightr-db-edge" || strings.HasSuffix(t, "-db-edge")) {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	if kind == "app" && !seen[EdgeNetwork] {
		out = append(out, EdgeNetwork)
	}
	return out
}

// EnsureNetwork creates the isolated bridge network if absent.
func (c *Client) EnsureNetwork(ctx context.Context, name string) error {
	if _, err := c.cli.NetworkInspect(ctx, name, client.NetworkInspectOptions{}); err == nil {
		return nil
	}
	_, err := c.cli.NetworkCreate(ctx, name, client.NetworkCreateOptions{
		Driver: "bridge",
		Labels: map[string]string{"lightr.managed": "true"},
	})
	if err != nil && !strings.Contains(strings.ToLower(err.Error()), "already exists") {
		return fmt.Errorf("create network %q: %w", name, err)
	}
	return nil
}

// RemoveNetwork removes a Docker bridge network (best-effort if already gone).
func (c *Client) RemoveNetwork(ctx context.Context, name string) error {
	if name == "" {
		return nil
	}
	_, err := c.cli.NetworkRemove(ctx, name, client.NetworkRemoveOptions{})
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "not found") {
		return nil
	}
	return err
}

// ConnectWithAlias attaches a container to a bridge network with the given DNS alias.
func (c *Client) ConnectWithAlias(ctx context.Context, netName, containerID, alias string) error {
	if netName == "" || containerID == "" {
		return nil
	}
	ep := &network.EndpointSettings{}
	if alias != "" {
		ep.Aliases = []string{alias}
	}
	_, err := c.cli.NetworkConnect(ctx, netName, client.NetworkConnectOptions{
		Container:      containerID,
		EndpointConfig: ep,
	})
	return err
}

// Disconnect detaches a container from a bridge network (best-effort).
func (c *Client) Disconnect(ctx context.Context, netName, containerID string) error {
	if netName == "" || containerID == "" {
		return nil
	}
	_, err := c.cli.NetworkDisconnect(ctx, netName, client.NetworkDisconnectOptions{
		Container: containerID,
		Force:     true,
	})
	return err
}

// SwapAlias safely cuts over a permanent internal DNS alias from an old draining
// container to a newly healthchecked container without leaving the new container
// disconnected if re-attach fails.
func (c *Client) SwapAlias(ctx context.Context, netName, oldCID, newCID, alias string) error {
	if netName == "" || alias == "" || newCID == "" {
		return nil
	}
	// First attach the alias to the new container; only detach old after new succeeds.
	if err := c.Disconnect(ctx, netName, newCID); err != nil && !strings.Contains(strings.ToLower(err.Error()), "not connected") {
		return fmt.Errorf("prepare new container alias: %w", err)
	}
	if err := c.ConnectWithAlias(ctx, netName, newCID, alias); err != nil {
		return fmt.Errorf("attach alias %q to new container: %w", alias, err)
	}
	if oldCID != "" && oldCID != newCID {
		if err := c.Disconnect(ctx, netName, oldCID); err == nil {
			// Reconnect old without the live alias so in-flight requests drain cleanly.
			_ = c.ConnectWithAlias(ctx, netName, oldCID, "")
		}
	}
	return nil
}
