package docker

import (
	"context"
	"fmt"
	"strings"

	"github.com/moby/moby/client"

	"engine/jobs"
)

func (c *Client) DiskUsage(ctx context.Context) (client.DiskUsageResult, error) {
	return c.cli.DiskUsage(ctx, client.DiskUsageOptions{})
}

func (c *Client) Images(ctx context.Context) (client.ImageListResult, error) {
	return c.cli.ImageList(ctx, client.ImageListOptions{All: true})
}

func (c *Client) Volumes(ctx context.Context) (client.VolumeListResult, error) {
	return c.cli.VolumeList(ctx, client.VolumeListOptions{})
}

func (c *Client) Networks(ctx context.Context) (client.NetworkListResult, error) {
	return c.cli.NetworkList(ctx, client.NetworkListOptions{})
}

// PruneTarget runs selective Docker pruning for containers, images, volumes, networks, buildcache, or all.
func (c *Client) PruneTarget(ctx context.Context, target string, emit jobs.Emit) (uint64, error) {
	var total uint64
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "" {
		t = "all"
	}
	if t == "containers" || t == "all" {
		res, err := c.cli.ContainerPrune(ctx, client.ContainerPruneOptions{})
		if err != nil {
			return total, err
		}
		total += res.Report.SpaceReclaimed
		if emit != nil {
			emit("stdout", fmt.Sprintf("pruned %d stopped containers (%d bytes)", len(res.Report.ContainersDeleted), res.Report.SpaceReclaimed))
		}
	}
	if t == "images" || t == "all" {
		res, err := c.cli.ImagePrune(ctx, client.ImagePruneOptions{})
		if err != nil {
			return total, err
		}
		total += res.Report.SpaceReclaimed
		if emit != nil {
			emit("stdout", fmt.Sprintf("pruned %d dangling images (%d bytes)", len(res.Report.ImagesDeleted), res.Report.SpaceReclaimed))
		}
	}
	if t == "buildcache" || t == "all" {
		res, err := c.cli.BuildCachePrune(ctx, client.BuildCachePruneOptions{})
		if err != nil {
			return total, err
		}
		total += res.Report.SpaceReclaimed
		if emit != nil {
			emit("stdout", fmt.Sprintf("pruned build cache (%d bytes)", res.Report.SpaceReclaimed))
		}
	}
	if t == "volumes" {
		res, err := c.cli.VolumePrune(ctx, client.VolumePruneOptions{})
		if err != nil {
			return total, err
		}
		total += res.Report.SpaceReclaimed
		if emit != nil {
			emit("stdout", fmt.Sprintf("pruned %d unused volumes (%d bytes)", len(res.Report.VolumesDeleted), res.Report.SpaceReclaimed))
		}
	}
	if t == "networks" || t == "all" {
		res, err := c.cli.NetworkPrune(ctx, client.NetworkPruneOptions{})
		if err != nil {
			return total, err
		}
		if emit != nil {
			emit("stdout", fmt.Sprintf("pruned %d unused networks", len(res.Report.NetworksDeleted)))
		}
	}
	return total, nil
}

// PruneServiceImages removes unused lightr/<serviceID>:* images beyond the keep list.
func (c *Client) PruneServiceImages(ctx context.Context, serviceID string, keepTags []string, emit jobs.Emit) (int, error) {
	keep := make(map[string]bool, len(keepTags))
	for _, t := range keepTags {
		if t != "" {
			keep[t] = true
		}
	}
	prefix := "lightr/" + serviceID + ":"
	res, err := c.cli.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, img := range res.Items {
		for _, tag := range img.RepoTags {
			if !strings.HasPrefix(tag, prefix) || keep[tag] {
				continue
			}
			if _, err := c.cli.ImageRemove(ctx, tag, client.ImageRemoveOptions{Force: false, PruneChildren: true}); err == nil {
				removed++
				if emit != nil {
					emit("stdout", "pruned old image "+tag)
				}
			}
		}
	}
	return removed, nil
}
