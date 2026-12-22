package config

import (
	"fmt"
	"os"
	"os/user"

	"gopkg.in/yaml.v3"
)

type Config struct {
	VaultPath    string `yaml:"vault_path"`
	DayPath      string `yaml:"day_subpath"`
	ProjectsPath string `yaml:"projects_subpath"`
	AreasPath    string `yaml:"areas_subpath"`
	ArchivesPath string `yaml:"archives_subpath"`
}

var ReadConfigMock func() (*Config, error)

func ReadConfig() (*Config, error) {
	if ReadConfigMock != nil {
		return ReadConfigMock()
	}
	usr, err := user.Current()
	if err != nil {
		return nil, fmt.Errorf("resolve current user: %w", err)
	}
	path := fmt.Sprintf("%s/.config/gnote/gnote.yaml", usr.HomeDir)
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("load config file: %w", err)
	}
	defer file.Close()

	var config Config
	decoder := yaml.NewDecoder(file)
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("parse config file %s: %w", path, err)
	}

	return &config, nil
}
