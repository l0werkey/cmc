package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const dir = ".cmc"

var lastModelPath = filepath.Join(dir, "last-model.json")

type LastModel struct {
	ProviderName string `json:"provider"`
	ModelID      string `json:"model_id"`
}

func SaveLastModel(m LastModel) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(lastModelPath, data, 0644)
}

func LoadLastModel() (*LastModel, error) {
	data, err := os.ReadFile(lastModelPath)
	if err != nil {
		return nil, err
	}
	var m LastModel
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

type ProjectConfig struct {
	Provider     string   `json:"provider,omitempty"`
	Model        string   `json:"model,omitempty"`
	MaxFileLines int      `json:"max_file_lines,omitempty"`
	Exclude      []string `json:"exclude,omitempty"`
	Files        []string `json:"files,omitempty"`
}

func LoadProjectConfig() (*ProjectConfig, error) {
	for _, name := range []string{"config.cmc.json", filepath.Join(dir, "config.json")} {
		data, err := os.ReadFile(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var cfg ProjectConfig
		if err := json.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		return &cfg, nil
	}
	return nil, nil
}
