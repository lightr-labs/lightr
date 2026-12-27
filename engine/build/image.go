package build

import (
	"context"

	"engine/docker"
	"engine/jobs"
)

// PullImage pulls a prebuilt container image using optional registry credentials.
func PullImage(ctx context.Context, dkr *docker.Client, ref, regURL, user, pass string, emit jobs.Emit) error {
	return dkr.Pull(ctx, ref, regURL, user, pass, emit)
}
