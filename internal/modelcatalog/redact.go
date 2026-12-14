package modelcatalog

import redactpkg "github.com/compozy/compozy/internal/redact"

// RedactString removes secret-shaped values from catalog errors.
func RedactString(value string) string {
	return redactpkg.String(value)
}

type discoverySecrets struct{ releases []func() }

func (s *discoverySecrets) register(value string) {
	s.releases = append(s.releases, redactpkg.RegisterRequiredSecret(value))
}

func (s *discoverySecrets) finish(rows []ModelRow, err error) error {
	defer func() {
		for _, release := range s.releases {
			release()
		}
	}()
	for i := range rows {
		rows[i].LastError = RedactString(rows[i].LastError)
	}
	if err == nil {
		return nil
	}
	return &redactedDiscoveryError{err: err, text: RedactString(err.Error())}
}

type redactedDiscoveryError struct {
	err  error
	text string
}

func (e *redactedDiscoveryError) Error() string { return e.text }
func (e *redactedDiscoveryError) Unwrap() error { return e.err }
