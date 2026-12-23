package setup

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Only files written by first setup are tracked. Never publish their contents
// or digests, or adopt an existing installation as an implicit baseline.
const baselineFile = "managed-files.json"

var managedFiles = [...]string{"ups.conf", "nut.conf"}

type baseline struct {
	Version int                         `json:"version"`
	Digests [len(managedFiles)][32]byte `json:"digests"`
}

func (s Service) completeSetup(files []configFile) error {
	if err := s.saveBaseline(files); err != nil {
		return err
	}
	return s.finishIntent()
}

func (s Service) saveBaseline(files []configFile) error {
	saved := baseline{Version: 1}
	for i, name := range managedFiles {
		if files[i].name != name {
			return errors.New("unexpected managed file")
		}
		saved.Digests[i] = fileDigest(files[i])
	}
	f, err := os.CreateTemp(s.Backups, ".managed-files-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(saved); err != nil {
		_ = f.Close()
		return err
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(s.Backups, baselineFile)); err != nil {
		return err
	}
	return syncDir(s.Backups)
}

func (s Service) clearBaseline() error {
	if err := os.Remove(filepath.Join(s.Backups, baselineFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncDir(s.Backups)
}

// Called only after pendingIntent has verified the private backup directory.
func (s Service) configurationStatus() (string, []string) {
	backups, err := os.OpenRoot(s.Backups)
	if err != nil {
		return "unknown", nil
	}
	defer backups.Close()
	record, err := s.readConfig(backups, baselineFile)
	if errors.Is(err, os.ErrNotExist) {
		return "untracked", nil
	}
	var saved baseline
	if err != nil || record.mode != 0600 || json.Unmarshal(record.data, &saved) != nil || saved.Version != 1 {
		return "unknown", nil
	}

	root, err := s.configRoot()
	if err != nil {
		return "unknown", nil
	}
	defer root.Close()
	var changed []string
	for i, name := range managedFiles {
		if saved.Digests[i] == [32]byte{} {
			return "unknown", nil
		}
		current, err := s.readConfig(root, name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "unknown", nil
		}
		if err != nil || fileDigest(current) != saved.Digests[i] {
			changed = append(changed, name)
		}
	}
	if len(changed) > 0 {
		return "changed", changed
	}
	return "matching", nil
}
