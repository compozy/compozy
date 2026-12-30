package redact

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"hash"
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
	holds        map[*SecretHold]struct{}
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
	fingerprint      [sha256.Size]byte
	material         [sha256.Size]byte
	values           []string
	sequences        []uint64
	secretEncodings  [][6]string
	minValueLen      int
	hasBracketSecret bool

	valueOnce    sync.Once
	valueBytes   [][]byte
	valueMatcher *multiPatternMatcher

	encodingOnce    sync.Once
	encodings       []string
	encodingMatcher *multiPatternMatcher
}

var emptySecretSnapshot = &SecretSnapshot{
	fingerprint: sha256.Sum256(nil),
	material:    sha256.Sum256(nil),
}

func newDynamicSecretRegistry() *dynamicSecretRegistry {
	registry := &dynamicSecretRegistry{values: make(map[string]secretRegistration)}
	registry.snapshot.Store(emptySecretSnapshot)
	return registry
}

// ContainsRegisteredSecret reports whether value contains runtime-registered secret material.
func ContainsRegisteredSecret(value string) bool {
	return dynamicSecrets.snapshot.Load().containsValueString(value)
}

func (s *SecretSnapshot) getValueBytes() [][]byte {
	s.valueOnce.Do(s.initValueMatcher)
	return s.valueBytes
}

func (s *SecretSnapshot) initValueMatcher() {
	if len(s.values) == 0 {
		return
	}
	vb := make([][]byte, len(s.values))
	for i, v := range s.values {
		vb[i] = []byte(v)
	}
	s.valueBytes = vb
	if len(s.values) > wmDirectLimit {
		s.valueMatcher = newMultiPatternMatcher(s.values)
	}
}

func (s *SecretSnapshot) containsValueString(text string) bool {
	if s == nil || len(s.values) == 0 || len(text) < s.minValueLen {
		return false
	}
	if len(s.values) <= wmDirectLimit {
		for _, secret := range s.values {
			if strings.Contains(text, secret) {
				return true
			}
		}
		return false
	}
	s.valueOnce.Do(s.initValueMatcher)
	return s.valueMatcher.containsString(text)
}

func (s *SecretSnapshot) containsValueBytes(text []byte) bool {
	if s == nil || len(s.values) == 0 || len(text) < s.minValueLen {
		return false
	}
	s.valueOnce.Do(s.initValueMatcher)
	if len(s.values) <= wmDirectLimit {
		for _, secret := range s.valueBytes {
			if bytes.Contains(text, secret) {
				return true
			}
		}
		return false
	}
	return s.valueMatcher.containsBytes(text)
}

func (s *SecretSnapshot) initEncodings() {
	if len(s.secretEncodings) == 0 {
		return
	}
	uniqueEncodings := make(map[string]struct{}, len(s.secretEncodings)*4)
	for i := range s.secretEncodings {
		for _, enc := range s.secretEncodings[i] {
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
	s.encodings = encoded
	if len(encoded) > wmDirectLimit {
		s.encodingMatcher = newMultiPatternMatcher(encoded)
	}
}

func (s *SecretSnapshot) getEncodings() []string {
	if s == nil || len(s.secretEncodings) == 0 {
		return nil
	}
	s.encodingOnce.Do(s.initEncodings)
	return s.encodings
}

func (s *SecretSnapshot) containsEncodingString(text string) bool {
	if s == nil || len(s.secretEncodings) == 0 || text == "" {
		return false
	}
	if len(s.secretEncodings) <= 2 {
		for i := range s.secretEncodings {
			if containsSecretEncoding(text, &s.secretEncodings[i]) {
				return true
			}
		}
		return false
	}
	s.encodingOnce.Do(s.initEncodings)
	if s.encodingMatcher != nil {
		return s.encodingMatcher.containsString(text)
	}
	for _, enc := range s.encodings {
		if strings.Contains(text, enc) {
			return true
		}
	}
	return false
}

// containsSecretEncoding scans only the forms that can add a match. An unpadded form is a prefix of
// its padded form, and the two alphabets or letter cases often produce the same text.
func containsSecretEncoding(text string, forms *[6]string) bool {
	std, url, lower, upper := forms[1], forms[3], forms[4], forms[5]
	return std != "" && (strings.Contains(text, std) || strings.Contains(text, lower) ||
		url != std && strings.Contains(text, url) || upper != lower && strings.Contains(text, upper))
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
	for hold := range r.holds {
		hold.values[secret] = r.values[secret]
		hold.dirty = true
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
	if len(r.values) == 0 {
		r.snapshot.Store(emptySecretSnapshot)
		return
	}
	secrets := make([]string, 0, len(r.values))
	for secret := range r.values {
		secrets = append(secrets, secret)
	}
	slices.SortFunc(secrets, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b))
	})
	// An unrelated temporary registration can disappear without changing the lifetime of any retained secret.
	var regStack [16 * 8]byte
	var registrations []byte
	if len(secrets)*8 <= len(regStack) {
		registrations = regStack[:0]
	} else {
		registrations = make([]byte, 0, len(secrets)*8)
	}
	secretEncodings := make([][6]string, len(secrets))
	sequences := make([]uint64, len(secrets))
	material := sha256.New()
	var buf [256]byte
	hasBracketSecret := false
	for i, secret := range secrets {
		reg := r.values[secret]
		registrations = binary.LittleEndian.AppendUint64(registrations, reg.sequence)
		secretEncodings[i] = reg.encodings
		sequences[i] = reg.sequence
		if !hasBracketSecret && (strings.IndexByte(secret, '[') >= 0 || strings.IndexByte(secret, ']') >= 0) {
			hasBracketSecret = true
		}
		writeLengthPrefixedStringHash(material, &buf, secret)
	}
	minValueLen := len(secrets[len(secrets)-1])
	var matSum [sha256.Size]byte
	material.Sum(matSum[:0])
	r.snapshot.Store(&SecretSnapshot{
		values:           secrets,
		sequences:        sequences,
		secretEncodings:  secretEncodings,
		minValueLen:      minValueLen,
		hasBracketSecret: hasBracketSecret,
		fingerprint:      sha256.Sum256(registrations),
		material:         matSum,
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
	if s.containsValueString(corpus.plain) {
		return true
	}
	if len(corpus.decoded) > 0 && s.containsValueBytes(corpus.decoded) {
		return true
	}
	return s.containsEncodingString(corpus.plain)
}

// EffectiveCorpusRevision hashes only the registered secrets in this snapshot that could affect corpus.
// Equal revisions for the same clean corpus prove identical redaction results across unrelated secret churn.
func (s *SecretSnapshot) EffectiveCorpusRevision(corpus *BinaryCorpus) ([sha256.Size]byte, bool) {
	return s.corpusRevision(corpus, func(hasher hash.Hash, buf *[256]byte, i int) {
		writeLengthPrefixedStringHash(hasher, buf, s.values[i])
	})
}

// EffectiveCorpusRegistration identifies the registrations, not the values, of the secrets that could
// affect corpus. A secret that is released and registered again gives a new result.
func (s *SecretSnapshot) EffectiveCorpusRegistration(corpus *BinaryCorpus) ([sha256.Size]byte, bool) {
	return s.corpusRevision(corpus, func(hasher hash.Hash, buf *[256]byte, i int) {
		binary.LittleEndian.PutUint64(buf[:8], s.sequences[i])
		_, _ = hasher.Write(buf[:8]) // hash.Hash documents that Write never returns an error.
	})
}

func (s *SecretSnapshot) corpusRevision(
	corpus *BinaryCorpus,
	write func(hasher hash.Hash, buf *[256]byte, secret int),
) ([sha256.Size]byte, bool) {
	if s == nil || corpus == nil || corpus.anyCanonicalUnsafe {
		return [sha256.Size]byte{}, false
	}
	if len(s.values) == 0 {
		return [sha256.Size]byte{}, true
	}
	plainHit := s.containsValueString(corpus.plain)
	decodedHit := len(corpus.decoded) > 0 && s.containsValueBytes(corpus.decoded)
	encHit := s.containsEncodingString(corpus.plain)
	if !plainHit && !decodedHit && !encHit {
		return [sha256.Size]byte{}, true
	}
	var valueBytes [][]byte
	if decodedHit {
		valueBytes = s.getValueBytes()
	}
	hasher := sha256.New()
	_, _ = hasher.Write([]byte{1})
	var buf [256]byte
	matchedAny := false
	for i, secret := range s.values {
		matched := s.secretMatchesCorpus(i, secret, valueBytes, corpus, plainHit, decodedHit, encHit)
		// Replacing a matched secret inserts Marker ("[REDACTED]"); a secret containing '[' or ']'
		// could then match across a newly introduced marker boundary, so include it whenever any
		// secret matches this corpus.
		if !matched && (!s.hasBracketSecret || !secretHasBracket(secret)) {
			continue
		}
		if matched {
			matchedAny = true
		}
		write(hasher, &buf, i)
	}
	if !matchedAny {
		return [sha256.Size]byte{}, true
	}
	var sum [sha256.Size]byte
	hasher.Sum(sum[:0])
	return sum, true
}

func (s *SecretSnapshot) secretMatchesCorpus(
	idx int,
	secret string,
	valueBytes [][]byte,
	corpus *BinaryCorpus,
	plainHit, decodedHit, encHit bool,
) bool {
	if plainHit && strings.Contains(corpus.plain, secret) {
		return true
	}
	if decodedHit && bytes.Contains(corpus.decoded, valueBytes[idx]) {
		return true
	}
	return encHit && containsSecretEncoding(corpus.plain, &s.secretEncodings[idx])
}

func secretHasBracket(secret string) bool {
	return strings.IndexByte(secret, '[') >= 0 || strings.IndexByte(secret, ']') >= 0
}

func writeLengthPrefixedStringHash(hasher hash.Hash, buf *[256]byte, secret string) {
	binary.LittleEndian.PutUint64(buf[:8], uint64(len(secret)))
	_, _ = hasher.Write(buf[:8])
	for rest := secret; rest != ""; {
		n := copy(buf[:], rest)
		_, _ = hasher.Write(buf[:n])
		rest = rest[n:]
	}
}

func (r *dynamicSecretRegistry) valuesSnapshot() []string {
	return r.snapshot.Load().values
}

func (r *dynamicSecretRegistry) encodingsSnapshot() []string {
	return r.snapshot.Load().getEncodings()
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
func SecretFingerprint() [sha256.Size]byte {
	return RegisteredSecretSnapshot().RegistrationFingerprint()
}

// RegistrationFingerprint identifies the continuous registrations of this snapshot.
func (s *SecretSnapshot) RegistrationFingerprint() [sha256.Size]byte { return s.fingerprint }

// MaterialFingerprint identifies the same redaction inputs across repeated registrations.
// The fingerprint is for in-process cache keys and must never be exposed or logged.
func (s *SecretSnapshot) MaterialFingerprint() [sha256.Size]byte { return s.material }
