package setup

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	ResetPreview = "reset-preview"
	ResetApply   = "reset"
)

func (s Service) monitorInactive(ctx context.Context) bool {
	state, _ := s.Run(ctx, "is-active", monitorUnit)
	return state == "inactive" || state == "failed"
}

func (s Service) reset(ctx context.Context, root *os.Root, files []configFile, reviewed []string) Result {
	if !unconfiguredMonitoring(files) || !s.monitorInactive(ctx) {
		return Result{Message: "Start over is unavailable for a running NUT monitor or custom NUT settings. Open UPS devices to review your equipment."}
	}
	plan := managedPlan(files[0].data)
	if !plan.valid() {
		return Result{Message: "Start over is available for a first USB setup created by PowerAcorn."}
	}
	id := plan[0].ID
	others := plan[1:].ids()
	if reviewed != nil && !slices.Equal(reviewed, plan.ids()) {
		return Result{Message: "The UPS list changed since your review. Open Start over again."}
	}
	original, err := s.originalFiles(files, plan)
	if err != nil {
		log.Printf("first UPS reset backup check: %v", err)
		return Result{Message: "PowerAcorn could not verify the original settings. The backup may be missing or the NUT configuration may have changed. Ask the host administrator to review the backup before trying again."}
	}
	if status, _ := s.configurationStatus(); status == "changed" || status == "unknown" {
		return Result{Message: "PowerAcorn could not confirm that the managed NUT files still match the verified setup. Review the files on the host before starting over."}
	}
	if reviewed == nil {
		if !s.verified(ctx, plan, true) {
			return Result{Message: "Start over requires current readings that confirm normal utility power. Check the UPS monitor before trying again."}
		}
		return Result{Ready: true, Identifier: id, Additional: others}
	}
	backup, err := os.MkdirTemp(s.Backups, "before-reset-")
	if err == nil {
		err = s.writeBackup(backup, files[:2])
	}
	if err != nil {
		log.Printf("first UPS pre-reset backup: %v", err)
		return Result{Message: "Could not back up the current NUT settings. Ask the host administrator to check disk space and permissions before retrying."}
	}
	if !s.verified(ctx, plan, true) {
		return Result{Message: "Start over requires current readings that confirm normal utility power. Check the UPS monitor before trying again."}
	}
	if !s.monitorInactive(ctx) || !s.unchanged(root, files) {
		return Result{Message: "NUT services or settings changed since review. Open Start over again."}
	}

	if err := s.recordIntent(plan, files, filepath.Base(backup)); err != nil {
		return Result{Message: "Could not save the Start over journal. Check storage and reopen UPS setup."}
	}
	drivers := plan.units()
	staged := append([]configFile(nil), files...)
	rollback := func(cause error) Result {
		log.Printf("first UPS reset failed for %s: %v", id, cause)
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		ok := true
		for i := range original {
			if !s.monitorInactive(cleanup) || !s.unchanged(root, staged) ||
				(!sameConfig(staged[i], files[i]) && s.replace(root, staged[i], files[i].data) != nil) {
				ok = false
				break
			}
			staged[i] = files[i]
		}
		if ok && syncDir(s.Config) == nil && s.unchanged(root, files) && s.monitorInactive(cleanup) {
			if _, err := s.Run(cleanup, append([]string{"start"}, drivers...)...); err == nil && s.monitorInactive(cleanup) && s.unchanged(root, files) {
				if _, err := s.Run(cleanup, "start", serverUnit); err == nil && s.unchanged(root, files) && s.verified(cleanup, plan, false) && s.finishIntent() == nil {
					return Result{Message: "Could not finish starting over. The prior monitoring configuration was restored."}
				}
			}
		}
		return Result{Message: "PowerAcorn could not finish the restore or confirm normal monitoring. Reopen UPS setup to recover Start over.", Issue: "rollback"}
	}
	if _, err := s.Run(ctx, append([]string{"stop", serverUnit}, drivers...)...); err != nil {
		return rollback(err)
	}
	if !s.monitorInactive(ctx) || !s.unchanged(root, files) {
		return rollback(errors.New("NUT services or settings changed during reset"))
	}
	// Restore MODE=none before removing the driver section so the native enumerator sees a fresh setup.
	for i := len(original) - 1; i >= 0; i-- {
		if !s.monitorInactive(ctx) || !s.unchanged(root, staged) {
			return rollback(errors.New("NUT services or settings changed during reset"))
		}
		if err := s.replace(root, files[i], original[i]); err != nil {
			return rollback(err)
		}
		staged[i].data = original[i]
	}
	if syncDir(s.Config) != nil || !s.monitorInactive(ctx) || !s.unchanged(root, staged) {
		return rollback(errors.New("NUT settings changed while restoring the original configuration"))
	}
	err = s.clearBaseline()
	if err == nil {
		err = s.finishIntent()
	}
	if err != nil {
		log.Printf("finish first setup reset: %v", err)
		return Result{Message: "Original NUT settings restored. Reopen UPS setup to check recovery."}
	}
	log.Printf("first UPS setup reset for %s", id)
	return Result{Ready: true, Identifier: id, Additional: others, Message: "Original NUT settings restored. Set up your USB UPS again."}
}
