package containers

import (
	"fmt"

	"github.com/knadh/koanf/v2"
)

type ContainersConfig struct {
	SecretsPrefix string `koanf:"secrets_prefix"`
	Compression   string `koanf:"compression"`
}

func NewContainersConfig(k *koanf.Koanf) (ContainersConfig, error) {
	c := DefaultContainersConfig()
	if err := k.UnmarshalWithConf("containers", &c, koanf.UnmarshalConf{}); err != nil {
		return ContainersConfig{}, fmt.Errorf("unable to create containers config: %w", err)
	}
	return c, nil
}

func (c ContainersConfig) String() string {
	return fmt.Sprintf("Secrets Prefix: %v\n Compression: %v\n", c.SecretsPrefix, c.Compression)
}

func DefaultContainersConfig() ContainersConfig {
	return ContainersConfig{
		SecretsPrefix: "materia-",
		Compression:   "",
	}
}

func (c ContainersConfig) Validate() error {
	if c.Compression != "" && (c.Compression != "zstd" && c.Compression != "gz" && c.Compression != "gzip") {
		return fmt.Errorf("invalid compression type: %v", c.Compression)
	}
	return nil
}
