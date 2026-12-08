package sops

import (
	"fmt"

	"github.com/knadh/koanf/v2"
)

type Config struct {
	BaseDir       string   `toml:"base_dir"`
	Suffix        string   `toml:"suffix"`
	GeneralVaults []string `toml:"vaults"`
	LoadAllVaults bool     `toml:"load_all_vaults"`
}

func (c Config) Validate() error {
	if c.BaseDir == "" {
		return fmt.Errorf("empty base path for sops")
	}
	return nil
}

func (c Config) SourceType() string { return "sops" }

func NewConfig(k *koanf.Koanf) (*Config, error) {
	var c Config
	c.BaseDir = k.String("sops.base_dir")
	if c.BaseDir == "" {
		c.BaseDir = "attributes"
	}
	c.GeneralVaults = k.Strings("sops.vaults")
	c.LoadAllVaults = k.Bool("sops.load_all_vaults")
	c.Suffix = k.String("sops.suffix")
	if len(c.GeneralVaults) == 0 {
		c.GeneralVaults = []string{"vault.yml", "attributes.yml"}
		if c.Suffix != "" {
			c.GeneralVaults = append(c.GeneralVaults, fmt.Sprintf("vault.%v.yml", c.Suffix))
			c.GeneralVaults = append(c.GeneralVaults, fmt.Sprintf("attributes.%v.yml", c.Suffix))
		}
	}
	return &c, nil
}

func (c *Config) Merge(other *Config) {
	if len(other.GeneralVaults) > 0 {
		c.GeneralVaults = append(c.GeneralVaults, other.GeneralVaults...)
	}
	if other.BaseDir != "" {
		c.BaseDir = other.BaseDir
	}
	if other.Suffix != "" {
		c.Suffix = other.Suffix
	}
	c.LoadAllVaults = other.LoadAllVaults
}

func (c Config) String() string {
	return fmt.Sprintf("Base Path: %v\nSuffix: %v\nVaults: %v\nLoad all vaults: %v\n", c.BaseDir, c.Suffix, c.GeneralVaults, c.LoadAllVaults)
}
