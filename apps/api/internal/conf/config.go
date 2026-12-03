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

	var config Bootstrap
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if err := yaml.Unmarshal(data, &config); err != nil {
			return nil, fmt.Errorf("parse %s: %w", file, err)
		}
	}
	if config.Dockery == nil {
		return nil, fmt.Errorf("config missing 'dockery' section")
	}

	// A legacy placeholder could silently create a new database or key file.
	for _, field := range []struct{ key, value string }{
		{"data.database.source", config.Data.Database.Source},
		{"dockery.keystore.private_path", config.Dockery.Keystore.PrivatePath},
		{"dockery.keystore.jwks_path", config.Dockery.Keystore.JWKSPath},
		{"dockery.webhook.secret_path", config.Dockery.Webhook.SecretPath},
	} {
		if strings.Contains(field.value, "${") {
			return nil, fmt.Errorf("set %s to a literal value to replace the configuration placeholder", field.key)
		}
	}
	return &config, nil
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
