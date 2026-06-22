package stash

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/lowerkey/cmc/internal/agent"
)

const (
	dir      = ".cmc"
	lastFile = ".cmc/last-stash"
)

type File struct {
	Path            string             `json:"path"`
	OriginalContent string             `json:"original_content"`
	ModifiedContent string             `json:"modified_content"`
	UnifiedDiff     string             `json:"unified_diff"`
	VerifyResult    agent.VerifyResult `json:"verify_result"`
}

type Stash struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Files     []File    `json:"files"`
}

func Path(id string) string {
	return filepath.Join(dir, id+".stash.json")
}

func Save(id string, files []File) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	s := Stash{ID: id, CreatedAt: time.Now(), Files: files}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(Path(id), data, 0644); err != nil {
		return err
	}
	return os.WriteFile(lastFile, []byte(id), 0644)
}

func Load(id string) (*Stash, error) {
	data, err := os.ReadFile(Path(id))
	if err != nil {
		return nil, fmt.Errorf("stash %q not found: %w", id, err)
	}
	var s Stash
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func LastID() (string, error) {
	data, err := os.ReadFile(lastFile)
	if err != nil {
		return "", fmt.Errorf("no previous run found, run cmc on your files first")
	}
	return string(data), nil
}

func Delete(id string) {
	os.Remove(Path(id)) //nolint
}
