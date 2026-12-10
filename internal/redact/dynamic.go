package redact

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	minDynamicSecretLength  = 8
	minRequiredSecretLength = 1
)

var dynamicSecrets = newDynamicSecretRegistry()

type dynamicSecretRegistry struct {
	mu           sync.Mutex
	values       map[string]secretRegistration
	registration uint64
	snapshot     atomic.Pointer[SecretSnapshot]
}

type secretRegistration struct {
	references int
	sequence   uint64
	encodings  [6]string
}

// SecretSnapshot pairs the registered secrets with their reversible encodings,
// derived once per change because redaction reads them for every string.
type SecretSnapshot struct {
	fingerprint [sha256.Size]byte
	material    [sha256.Size]byte
	values      []string
	valueBytes  [][]byte
	encodings   []string
}

func newDynamicSecretRegistry() *dynamicSecretRegistry {
	registry := &dynamicSecretRegistry{values: make(map[string]secretRegistration)}
	registry.snapshot.Store(&SecretSnapshot{fingerprint: sha256.Sum256(nil), material: sha256.Sum256(nil)})
	return registry
}

// ContainsRegisteredSecret reports whether value contains runtime-registered secret material.
func ContainsRegisteredSecret(value string) bool {
	for _, secret := range dynamicSecrets.valuesSnapshot() {
		if strings.Contains(value, secret) {
			return true
		}
	}
	return false
}

// RegisterDynamicSecret registers heuristic runtime material and returns an idempotent cleanup.
func RegisterDynamicSecret(value string) func() {
	return registerSecret(value, minDynamicSecretLength)
}

// RegisterRequiredSecret registers nonblank caller-classified secret material and returns an idempotent cleanup.
func RegisterRequiredSecret(value string) func() {
	return registerSecret(value, minRequiredSecretLength)
}

func registerSecret(value string, minimumLength int) func() {
	secret := strings.TrimSpace(value)
	if len(secret) < minimumLength {
		return func() {}
	}
	dynamicSecrets.register(secret)

	return sync.OnceFunc(func() {
		dynamicSecrets.unregister(secret)
	})
}

func (r *dynamicSecretRegistry) register(secret string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.values[secret]
	if entry.references > 0 {
		entry.references++
		r.values[secret] = entry
		return
	}
	r.registration++
	r.values[secret] = secretRegistration{
		references: 1,
		sequence:   r.registration,
		encodings:  encodeSingleSecret(secret),
	}
	r.storeSnapshotLocked()
}

func encodeSingleSecret(secret string) [6]string {
	secretBytes := []byte(secret)
	hexSecret := hex.EncodeToString(secretBytes)
	return [6]string{
		base64.StdEncoding.EncodeToString(secretBytes),
		base64.RawStdEncoding.EncodeToString(secretBytes),
		base64.URLEncoding.EncodeToString(secretBytes),
		base64.RawURLEncoding.EncodeToString(secretBytes),
		hexSecret,
		strings.ToUpper(hexSecret),
	}
}

func (r *dynamicSecretRegistry) unregister(secret string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, present := r.values[secret]
	if !present {
		return
	}
	if entry.references > 1 {
		entry.references--
		r.values[secret] = entry
		return
	}
	delete(r.values, secret)
	r.storeSnapshotLocked()
}

func (r *dynamicSecretRegistry) storeSnapshotLocked() {
	secrets := make([]string, 0, len(r.values))
	for secret := range r.values {
		secrets = append(secrets, secret)
	}
	slices.SortFunc(secrets, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b))
	})
	// An unrelated temporary registration can disappear without changing the lifetime of any retained secret.
	registrations := make([]byte, 0, len(secrets)*8)
	valueBytes := make([][]byte, len(secrets))
	uniqueEncodings := make(map[string]struct{}, len(secrets)*4)
	material := sha256.New()
	var size [8]byte
	for i, secret := range secrets {
		reg := r.values[secret]
		registrations = binary.LittleEndian.AppendUint64(registrations, reg.sequence)
		secBytes := []byte(secret)
		valueBytes[i] = secBytes
		binary.LittleEndian.PutUint64(size[:], uint64(len(secret)))
		// The concrete SHA-256 writer never returns an error.
		_, _ = material.Write(size[:])
		_, _ = material.Write(secBytes)
		for _, enc := range reg.encodings {
			if enc != "" {
				uniqueEncodings[enc] = struct{}{}
			}
		}
	}
	encoded := make([]string, 0, len(uniqueEncodings))
	for value := range uniqueEncodings {
		encoded = append(encoded, value)
	}
	slices.SortFunc(encoded, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b))
	})
	r.snapshot.Store(&SecretSnapshot{
		values:      secrets,
		valueBytes:  valueBytes,
		encodings:   encoded,
		fingerprint: sha256.Sum256(registrations),
		material:    [sha256.Size]byte(material.Sum(nil)),
	})
}

// MayAffectCorpus reports whether any registered secret or reversible encoding in this snapshot
// could match a previously indexed corpus of JSON string tokens and their decoded binary payloads.
// A false return proves the snapshot cannot trigger any dynamic-secret redaction on the corpus.
func (s *SecretSnapshot) MayAffectCorpus(corpus *BinaryCorpus) bool {
	if s == nil || corpus == nil {
		return true
	}
	if corpus.anyCanonicalUnsafe {
		return true
	}
	if len(s.values) == 0 {
		return false
	}
	for i, secret := range s.values {
		if strings.Contains(corpus.plain, secret) {
			return true
		}
		if len(corpus.decoded) > 0 && bytes.Contains(corpus.decoded, s.valueBytes[i]) {
			return true
		}
	}
	for _, enc := range s.encodings {
		if strings.Contains(corpus.plain, enc) {
			return true
		}
	}
	return false
}

func (r *dynamicSecretRegistry) valuesSnapshot() []string {
	return r.snapshot.Load().values
}

func (r *dynamicSecretRegistry) encodingsSnapshot() []string {
	return r.snapshot.Load().encodings
}

// RegisteredSecretSnapshot captures one immutable set of registered secrets for redaction.
func RegisteredSecretSnapshot() *SecretSnapshot { return dynamicSecrets.snapshot.Load() }

// WithCurrentSecretSnapshot checks against an immutable snapshot and repeats under the
// registry lock only if registrations changed during the first check. The callback must
// replace its results on each call and must not register or release secrets.
func WithCurrentSecretSnapshot(check func(*SecretSnapshot)) {
	dynamicSecrets.withCurrentSnapshot(check)
}

func (r *dynamicSecretRegistry) withCurrentSnapshot(check func(*SecretSnapshot)) {
	snapshot := r.snapshot.Load()
	check(snapshot)
	if snapshot.fingerprint == r.snapshot.Load().fingerprint {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	check(r.snapshot.Load())
}

// SecretFingerprint identifies the current continuous registrations without exposing their values.
func SecretFingerprint() [sha256.Size]byte { return RegisteredSecretSnapshot().fingerprint }

// MaterialFingerprint identifies the same redaction inputs across repeated registrations.
// The fingerprint is for in-process cache keys and must never be exposed or logged.
func (s *SecretSnapshot) MaterialFingerprint() [sha256.Size]byte { return s.material }
