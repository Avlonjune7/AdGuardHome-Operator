package home

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/renameio/v2/maybe"
)

// Paths are derived from this instance, never from an uploaded file. A nil
// value means the file did not exist before the transaction.
type migrationJournal struct {
	pending string
	files   []string
}

func newMigrationJournal(path, dir string) migrationJournal {
	return migrationJournal{pending: path + ".migration-pending", files: []string{
		path, filepath.Join(dir, "operators.json"), filepath.Join(dir, "operator-overrides.json"), filepath.Join(dir, "operator-updates.json"),
	}}
}

func (j migrationJournal) begin() error {
	if _, err := os.Lstat(j.pending); !errors.Is(err, os.ErrNotExist) {
		return errors.New("存在未恢复的迁移，请检查服务日志")
	}
	old := make([][]byte, len(j.files))
	for i, path := range j.files {
		data, err := os.ReadFile(path)
		if err == nil {
			old[i] = data
		} else if i == 0 || !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	b, err := json.Marshal(old)
	if err != nil {
		return err
	}
	return maybe.WriteFile(j.pending, b, 0600)
}

// Idempotent even when interrupted half-way through rollback.
func (j migrationJournal) recover() error {
	b, err := os.ReadFile(j.pending)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var old [][]byte
	if json.Unmarshal(b, &old) != nil || len(old) != len(j.files) || len(old[0]) == 0 {
		return errors.New("invalid migration journal")
	}
	for i, path := range j.files {
		if old[i] == nil {
			err = os.Remove(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
		} else {
			err = maybe.WriteFile(path, old[i], 0600)
		}
		if err != nil {
			return fmt.Errorf("restoring %s: %w", path, err)
		}
	}
	return os.Remove(j.pending)
}
