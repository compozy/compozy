package vault

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/ctxlock"
)

const maxSwapSecretAttempts = 4

// Service resolves env-backed and vault-backed secret references.
type Service struct {
	store       Store
	keys        KeyProvider
	lookupEnv   func(string) (string, bool)
	now         func() time.Time
	writeMu     ctxlock.Mutex
	refVersions map[string]uint64
}

// SecretRollback captures one atomic secret mutation so rollback only reverts the exact stored ciphertext and version.
type SecretRollback struct {
	ref     string
	prior   *Record
	written *Record
	version uint64
}

// Option customizes the vault service.
type Option func(*Service)

// WithLookupEnv injects env lookup for tests and daemon composition.
func WithLookupEnv(lookup func(string) (string, bool)) Option {
	return func(service *Service) {
		service.lookupEnv = lookup
	}
}

// WithNow injects the service clock.
func WithNow(now func() time.Time) Option {
	return func(service *Service) {
		service.now = now
	}
}

// NewService constructs a vault service.
func NewService(store Store, keys KeyProvider, opts ...Option) (*Service, error) {
	if store == nil {
		return nil, errors.New("vault: store is required")
	}
	if keys == nil {
		return nil, errors.New("vault: key provider is required")
	}
	service := &Service{
		store:     store,
		keys:      keys,
		lookupEnv: os.LookupEnv,
		now: func() time.Time {
			return time.Now().UTC()
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(service)
		}
	}
	if service.lookupEnv == nil {
		service.lookupEnv = os.LookupEnv
	}
	if service.now == nil {
		service.now = func() time.Time {
			return time.Now().UTC()
		}
	}
	return service, nil
}

// PutSecret encrypts and stores one vault-backed secret ref.
func (s *Service) PutSecret(ctx context.Context, ref string, kind string, plaintext string) (Metadata, error) {
	if ctx == nil {
		return Metadata{}, errors.New("vault: put secret context is required")
	}
	normalized := NormalizeRef(ref)
	if err := ValidateSecretRef(normalized); err != nil {
		return Metadata{}, err
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return Metadata{}, fmt.Errorf("vault: acquire write lock for put %q: %w", normalized, err)
	}
	defer s.writeMu.Unlock()
	normalizedKind := strings.TrimSpace(kind)
	if normalizedKind == "" {
		existing, err := s.store.GetVaultSecret(ctx, normalized)
		switch {
		case err == nil:
			normalizedKind = existing.Kind
		case errors.Is(err, ErrSecretNotFound):
		default:
			return Metadata{}, err
		}
	}
	meta, err := s.putSecret(ctx, normalized, normalizedKind, plaintext)
	if err != nil {
		return Metadata{}, err
	}
	s.bumpRefVersionLocked(normalized)
	return meta, nil
}

func (s *Service) putSecret(ctx context.Context, normalized, normalizedKind, plaintext string) (Metadata, error) {
	key, err := s.keys.Key()
	if err != nil {
		return Metadata{}, err
	}
	identity, err := newCiphertextIdentity(normalized, normalizedKind)
	if err != nil {
		return Metadata{}, err
	}
	encrypted, err := encryptValue(key, plaintext, identity)
	if err != nil {
		return Metadata{}, err
	}
	now := s.now()
	record := Record{
		Ref:            normalized,
		Kind:           normalizedKind,
		EncryptedValue: encrypted,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.store.PutVaultSecret(ctx, record); err != nil {
		return Metadata{}, err
	}
	stored, err := s.store.GetVaultSecret(ctx, normalized)
	if err != nil {
		return Metadata{}, err
	}
	return metadataForRecord(stored), nil
}

// ResolveRef resolves env: and vault: refs to plaintext for launch-time injection.
func (s *Service) ResolveRef(ctx context.Context, ref string) (string, error) {
	if ctx == nil {
		return "", errors.New("vault: resolve ref context is required")
	}
	normalized := NormalizeRef(ref)
	switch {
	case IsEnvRef(normalized):
		envName, err := EnvNameFromRef(normalized)
		if err != nil {
			return "", err
		}
		value, ok := s.lookupEnv(envName)
		if !ok || strings.TrimSpace(value) == "" {
			return "", fmt.Errorf("%w: env:%s", ErrMissingSecret, envName)
		}
		return value, nil
	case IsSecretRef(normalized):
		if err := ValidateSecretRef(normalized); err != nil {
			return "", err
		}
		return s.resolveStored(ctx, normalized)
	default:
		return "", fmt.Errorf("%w: %s", ErrUnsupportedSecretRef, normalized)
	}
}

func (s *Service) resolveStored(ctx context.Context, normalized string) (string, error) {
	record, err := s.store.GetVaultSecret(ctx, normalized)
	if err != nil {
		return "", err
	}
	identity, err := newCiphertextIdentity(normalized, record.Kind)
	if err != nil {
		return "", err
	}
	key, err := s.keys.Key()
	if err != nil {
		return "", err
	}
	value, err := decryptValue(key, record.EncryptedValue, identity)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(value) == "" && !identity.allowsEmptyLiteral() {
		return "", fmt.Errorf("%w: %s", ErrMissingSecret, normalized)
	}
	return value, nil
}

// GetMetadata returns redacted metadata for one vault-backed ref.
func (s *Service) GetMetadata(ctx context.Context, ref string) (Metadata, error) {
	return ReadMetadata(ctx, s.store, ref)
}

// ReadMetadata returns redacted metadata from a read-only record source.
func ReadMetadata(ctx context.Context, source ReadStore, ref string) (Metadata, error) {
	normalized := NormalizeRef(ref)
	if err := ValidateSecretRef(normalized); err != nil {
		return Metadata{}, err
	}
	record, err := source.GetVaultSecret(ctx, normalized)
	if err != nil {
		return Metadata{}, err
	}
	return metadataForRecord(record), nil
}

// ListMetadata returns redacted metadata for a ref prefix.
func (s *Service) ListMetadata(ctx context.Context, prefix string) ([]Metadata, error) {
	normalizedPrefix := NormalizeRef(prefix)
	if err := ValidateSecretRefPrefix(normalizedPrefix); err != nil {
		return nil, err
	}
	records, err := s.store.ListVaultSecrets(ctx, normalizedPrefix)
	if err != nil {
		return nil, err
	}
	values := make([]Metadata, 0, len(records))
	for _, record := range records {
		if strings.HasPrefix(NormalizeRef(record.Ref), sourceNamespacePrefix) {
			continue
		}
		values = append(values, metadataForRecord(record))
	}
	return values, nil
}

// DeleteSecret removes one vault-backed ref.
func (s *Service) DeleteSecret(ctx context.Context, ref string) error {
	if ctx == nil {
		return errors.New("vault: delete secret context is required")
	}
	normalized := NormalizeRef(ref)
	if err := ValidateSecretRef(normalized); err != nil {
		return err
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return fmt.Errorf("vault: acquire write lock for delete %q: %w", normalized, err)
	}
	defer s.writeMu.Unlock()
	if err := s.store.DeleteVaultSecret(ctx, normalized); err != nil {
		return err
	}
	s.bumpRefVersionLocked(normalized)
	return nil
}

// SwapSecret atomically updates or deletes ref when its plaintext differs from value and returns a rollback token.
func (s *Service) SwapSecret(
	ctx context.Context,
	ref string,
	kind string,
	value string,
) (*SecretRollback, bool, error) {
	if ctx == nil {
		return nil, false, errors.New("vault: swap secret context is required")
	}
	normalized := NormalizeRef(ref)
	if err := ValidateSecretRef(normalized); err != nil {
		return nil, false, err
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return nil, false, fmt.Errorf("vault: acquire write lock for swap %q: %w", normalized, err)
	}
	defer s.writeMu.Unlock()
	for range maxSwapSecretAttempts {
		if err := ctx.Err(); err != nil {
			return nil, false, fmt.Errorf("vault: swap secret %q canceled: %w", normalized, err)
		}
		prior, priorPlain, err := s.readPriorRecord(ctx, normalized)
		if err != nil {
			return nil, false, err
		}
		if (prior == nil && value == "") || (prior != nil && priorPlain == value) {
			return nil, false, nil
		}
		next, err := s.buildReplacementRecord(normalized, kind, value, prior)
		if err != nil {
			return nil, false, err
		}
		version, swapped, err := s.compareAndSwapRecord(ctx, normalized, prior, 0, next)
		if err != nil {
			return nil, false, err
		}
		if swapped {
			return &SecretRollback{ref: normalized, prior: prior, written: next, version: version}, true, nil
		}
	}
	return nil, false, errors.New("vault: concurrent secret modification")
}

// RevertSecret atomically restores a prior secret only when the stored ciphertext and version still match rb.
func (s *Service) RevertSecret(ctx context.Context, rb *SecretRollback) (bool, error) {
	if rb == nil {
		return false, nil
	}
	if ctx == nil {
		return false, errors.New("vault: revert secret context is required")
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return false, fmt.Errorf("vault: acquire write lock for revert %q: %w", rb.ref, err)
	}
	defer s.writeMu.Unlock()
	_, swapped, err := s.compareAndSwapRecord(ctx, rb.ref, rb.written, rb.version, rb.prior)
	if err != nil {
		return false, fmt.Errorf("vault: revert secret %q: %w", rb.ref, err)
	}
	return swapped, nil
}

func (s *Service) readPriorRecord(ctx context.Context, normalized string) (*Record, string, error) {
	record, err := s.store.GetVaultSecret(ctx, normalized)
	if errors.Is(err, ErrSecretNotFound) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("vault: read prior secret %q: %w", normalized, err)
	}
	identity, err := newCiphertextIdentity(normalized, record.Kind)
	if err != nil {
		return nil, "", fmt.Errorf("vault: build ciphertext identity for %q: %w", normalized, err)
	}
	key, err := s.keys.Key()
	if err != nil {
		return nil, "", fmt.Errorf("vault: load encryption key for %q: %w", normalized, err)
	}
	plain, err := decryptValue(key, record.EncryptedValue, identity)
	if err != nil {
		return nil, "", fmt.Errorf("vault: decrypt prior secret %q: %w", normalized, err)
	}
	return &record, plain, nil
}

func (s *Service) buildReplacementRecord(
	normalized string,
	kind string,
	value string,
	prior *Record,
) (*Record, error) {
	if value == "" {
		return nil, nil
	}
	normalizedKind := strings.TrimSpace(kind)
	if normalizedKind == "" && prior != nil {
		normalizedKind = prior.Kind
	}
	key, err := s.keys.Key()
	if err != nil {
		return nil, fmt.Errorf("vault: load encryption key for replacement %q: %w", normalized, err)
	}
	identity, err := newCiphertextIdentity(normalized, normalizedKind)
	if err != nil {
		return nil, fmt.Errorf("vault: build replacement ciphertext identity for %q: %w", normalized, err)
	}
	encrypted, err := encryptValue(key, value, identity)
	if err != nil {
		return nil, fmt.Errorf("vault: encrypt replacement secret %q: %w", normalized, err)
	}
	now := s.now()
	return &Record{
		Ref:            normalized,
		Kind:           normalizedKind,
		EncryptedValue: encrypted,
		CreatedAt:      now,
		UpdatedAt:      now,
	}, nil
}

func (s *Service) compareAndSwapRecord(
	ctx context.Context,
	normalized string,
	expected *Record,
	expectedVersion uint64,
	replacement *Record,
) (uint64, bool, error) {
	if cs, ok := s.store.(ConditionalStore); ok {
		version, swapped, err := cs.CompareAndSwapVaultSecret(ctx, normalized, expected, expectedVersion, replacement)
		if err != nil {
			return 0, false, fmt.Errorf("vault: compare-and-swap secret %q: %w", normalized, err)
		}
		return version, swapped, nil
	}
	if expectedVersion != 0 && s.refVersions[normalized] != expectedVersion {
		return 0, false, nil
	}
	current, err := s.store.GetVaultSecret(ctx, normalized)
	switch {
	case errors.Is(err, ErrSecretNotFound):
		if expected != nil {
			return 0, false, nil
		}
	case err != nil:
		return 0, false, fmt.Errorf("vault: read secret %q for compare-and-swap: %w", normalized, err)
	default:
		if expected == nil || current.EncryptedValue != expected.EncryptedValue {
			return 0, false, nil
		}
	}
	if replacement == nil {
		if err := s.store.DeleteVaultSecret(ctx, normalized); err != nil && !errors.Is(err, ErrSecretNotFound) {
			return 0, false, fmt.Errorf("vault: delete secret %q for compare-and-swap: %w", normalized, err)
		}
		return s.bumpRefVersionLocked(normalized), true, nil
	}
	if err := s.store.PutVaultSecret(ctx, *replacement); err != nil {
		return 0, false, fmt.Errorf("vault: write secret %q for compare-and-swap: %w", normalized, err)
	}
	return s.bumpRefVersionLocked(normalized), true, nil
}

func (s *Service) bumpRefVersionLocked(normalized string) uint64 {
	if s.refVersions == nil {
		s.refVersions = map[string]uint64{}
	}
	next := s.refVersions[normalized] + 1
	s.refVersions[normalized] = next
	return next
}

func metadataForRecord(record Record) Metadata {
	return Metadata{
		Ref:       NormalizeRef(record.Ref),
		Kind:      strings.TrimSpace(record.Kind),
		Present:   strings.TrimSpace(record.EncryptedValue) != "",
		CreatedAt: record.CreatedAt,
		UpdatedAt: record.UpdatedAt,
	}
}

// ListExtensionMetadata delegates instance ownership filtering to the owning store without loading unrelated secrets.
func (s *Service) ListExtensionMetadata(ctx context.Context, name string) ([]Metadata, error) {
	owner, ok := s.store.(interface {
		ListExtensionVaultMetadata(context.Context, string) ([]Metadata, error)
	})
	if !ok {
		return nil, errors.New("vault: extension metadata store is unavailable")
	}
	return owner.ListExtensionVaultMetadata(ctx, name)
}
