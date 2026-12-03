package conf

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Bootstrap struct {
	Server  Server   `yaml:"server"`
	Data    Data     `yaml:"data"`
	Dockery *Dockery `yaml:"dockery"`
}

type Server struct {
	HTTP HTTP `yaml:"http"`
}

type HTTP struct {
	Network string         `yaml:"network"`
	Addr    string         `yaml:"addr"`
	Timeout *time.Duration `yaml:"timeout"`
}

type Data struct {
	Database Database `yaml:"database"`
}

type Database struct {
	Driver string `yaml:"driver"`
	Source string `yaml:"source"`
}

// Load accepts a single config file or a directory of YAML and JSON files,
// processed in filename order so a later file can override individual keys.
func Load(path string) (*Bootstrap, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	files := []string{path}
	if info.IsDir() {
		files, err = configFiles(path)
		if err != nil {
			return nil, err
		}
	}

	documents := make([]yaml.Node, len(files))
	values := make(map[string]any)
	for i, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if err := yaml.Unmarshal(data, &documents[i]); err != nil {
			return nil, fmt.Errorf("parse %s: %w", file, err)
		}
		var overlay map[string]any
		if err := documents[i].Decode(&overlay); err != nil {
			return nil, fmt.Errorf("parse %s: %w", file, err)
		}
		mergeConfig(values, overlay)
	}

	// Resolve references against the fully merged configuration before
	// decoding runtime settings. Keep the original YAML nodes so unquoted
	// strings with leading zeros retain their spelling in string fields.
	var config Bootstrap
	for i, file := range files {
		if err := resolveConfigReferences(&documents[i], values); err != nil {
			return nil, fmt.Errorf("resolve config %s: %w", file, err)
		}
		if err := documents[i].Decode(&config); err != nil {
			return nil, fmt.Errorf("decode config %s: %w", file, err)
		}
	}
	if config.Dockery == nil {
		return nil, fmt.Errorf("config missing 'dockery' section")
	}
	return &config, nil
}

func mergeConfig(base, overlay map[string]any) {
	for key, value := range overlay {
		original, sameMap := base[key].(map[string]any)
		replacement, nestedMap := value.(map[string]any)
		if sameMap && nestedMap {
			mergeConfig(original, replacement)
		} else {
			base[key] = value
		}
	}
}

func configFiles(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case ".yaml", ".yml", ".json":
			files = append(files, filepath.Join(path, entry.Name()))
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no YAML or JSON config files in %s", path)
	}
	return files, nil
}
