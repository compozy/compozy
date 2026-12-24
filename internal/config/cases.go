package config

import (
	"errors"
	"time"
)

type CasesConfig struct {
	Retention time.Duration `toml:"retention"`
}
type casesOverlay struct {
	Retention *time.Duration `toml:"retention"`
}

func (c CasesConfig) Validate() error {
	if c.Retention != 0 && c.Retention < 48*time.Hour {
		return errors.New("cases.retention must be zero or at least 48h")
	}
	return nil
}
