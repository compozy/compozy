package config

import (
	"errors"
	"time"
)

type CredentialsConfig struct {
	RequestTTL string `toml:"request_ttl"`
	MaxGrant   string `toml:"max_grant"`
}
type credentialsOverlay struct {
	RequestTTL *string `toml:"request_ttl"`
	MaxGrant   *string `toml:"max_grant"`
}

func (o credentialsOverlay) apply(c *CredentialsConfig) {
	if o.RequestTTL != nil {
		c.RequestTTL = *o.RequestTTL
	}
	if o.MaxGrant != nil {
		c.MaxGrant = *o.MaxGrant
	}
}
func (c CredentialsConfig) validate() error {
	ttl, err := time.ParseDuration(c.RequestTTL)
	if err != nil || ttl < 10*time.Minute || ttl > 72*time.Hour {
		return errors.New("credentials.request_ttl must be between 10m and 72h")
	}
	limit, err := time.ParseDuration(c.MaxGrant)
	if err != nil || limit < 0 || limit > 24*time.Hour {
		return errors.New("credentials.max_grant must be between 0 and 24h")
	}
	return nil
}
func (c CredentialsConfig) Limits() (time.Duration, time.Duration) {
	ttl, _ := time.ParseDuration(c.RequestTTL)
	limit, _ := time.ParseDuration(c.MaxGrant)
	return ttl, limit
}
