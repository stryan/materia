package source

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/knadh/koanf/v2"
)

type SourceConfig struct {
	URL  string `toml:"url" json:"url" yaml:"url" koanf:"url"`
	Kind string `toml:"kind" json:"kind" yaml:"kind" koanf:"kind"`
}

func NewSourceConfig(k *koanf.Koanf) (SourceConfig, error) {
	sc := SourceConfig{}
	if err := k.UnmarshalWithConf("source", &sc, koanf.UnmarshalConf{}); err != nil {
		return SourceConfig{}, fmt.Errorf("unable to create source config: %w", err)
	}
	return sc, nil
}

func (c SourceConfig) String() string {
	safeURL := "redacted-url"
	u, err := url.Parse(c.URL)
	if err == nil {
		safeURL = u.Redacted()
	}

	return fmt.Sprintf("Kind: %v\nURL: %v\n", c.Kind, safeURL)
}

func (c SourceConfig) Validate() error {
	if c.URL != "" {
		_, err := url.Parse(c.URL)
		if err != nil {
			return fmt.Errorf("source url is invalid: %w", err)
		}
	}
	if c.Kind != "" && c.URL == "" {
		return fmt.Errorf("source kind %v specified with no url", c.Kind)
	}
	if c.URL != "" && c.Kind == "" {
		return errors.New("source has URL but no kind")
	}
	return nil
}
