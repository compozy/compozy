package vault

import (
	"context"
	"regexp"
)

const (
	sourceNamespacePrefix = "vault:credentials/"
	sourceRecordKind      = "onepassword_service_account"
)

var credentialTokenPattern = regexp.MustCompile(
	"^" + sourceNamespacePrefix + "[0-7][0-9A-HJKMNP-TV-Z]{25}/onepassword$",
)

func IsCredentialTokenRecord(ref, kind string) bool {
	return kind == sourceRecordKind && credentialTokenPattern.MatchString(ref)
}

func CredentialTokenRef(profileID string) (string, error) {
	ref := sourceNamespacePrefix + profileID + "/onepassword"
	if !credentialTokenPattern.MatchString(ref) {
		return "", ErrUnsupportedSecretRef
	}
	return ref, nil
}

// PutCredentialToken uses the same transaction as the connection.
func (s *Service) PutCredentialToken(ctx context.Context, profileID, token string) (string, error) {
	ref, err := CredentialTokenRef(profileID)
	if err != nil {
		return "", err
	}
	if _, err := s.putSecret(ctx, ref, sourceRecordKind, token); err != nil {
		return "", err
	}
	return ref, nil
}

func (s *Service) ResolveCredentialToken(ctx context.Context, profileID string) (string, error) {
	ref, err := CredentialTokenRef(profileID)
	if err != nil {
		return "", err
	}
	return s.resolveStored(ctx, ref)
}
