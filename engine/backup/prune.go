package backup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"engine/core"
	"engine/crypto"
	"engine/jobs"
)

func Prune(ctx context.Context, db *core.DB, cipher *crypto.Cipher, scheduleID, providerID string, keep int, emit jobs.Emit) {
	if keep <= 0 {
		return
	}
	list, err := db.ListJobs(ctx, "", "backup", 500)
	if err != nil {
		return
	}
	var matching []core.Job
	for _, j := range list {
		if j.ScheduleID == scheduleID && j.Status == core.JobSucceeded {
			matching = append(matching, j)
		}
	}
	sort.Slice(matching, func(i, j int) bool { return matching[i].CreatedAt > matching[j].CreatedAt })
	if len(matching) <= keep {
		return
	}
	for _, old := range matching[keep:] {
		if providerID != "" && old.ProviderID == providerID {
			if err := Delete(ctx, db, cipher, providerID, old.ArtifactKey); err != nil {
				if emit != nil {
					emit("stderr", fmt.Sprintf("Failed to prune remote backup %s: %v", old.ID, err))
				}
				continue
			}
		} else if old.ProviderID == "" && old.ArtifactKey != "" && filepath.IsAbs(old.ArtifactKey) {
			_ = os.Remove(old.ArtifactKey)
		} else if old.ProviderID != providerID {
			continue
		}
		_ = db.DeleteJob(ctx, old.ID)
		if emit != nil {
			emit("stdout", fmt.Sprintf("Pruned backup %s", old.ID))
		}
	}
}
