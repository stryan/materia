package materia

import (
	"context"
	"fmt"
)

type LockConfig struct {
	Type    string `toml:"type" koanf:"type"`
	Timeout int    `toml:"timeout" koanf:"timeout"`
	LockDir string `toml:"lock_dir" koanf:"lock_dir"`
}

func (lc LockConfig) String() string {
	result := fmt.Sprintf("Type: %v\nTimeout: %v\n", lc.Type, lc.Timeout)
	if lc.Type == "file" {
		result += fmt.Sprintf("Lock dir: %v\n", lc.LockDir)
	}
	return result
}

type Locker interface {
	Lock() error
	LockOrWait(context.Context) error
	Unlock() error
	Close() error
}
