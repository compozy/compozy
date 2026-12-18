package globaldb

import (
	"crypto/sha256"
	"database/sql/driver"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/store"
	"modernc.org/sqlite"
)

// SQLite feeds DISTINCT units from the same authorized cut that computes the
// page boundary. Adding their SHA-256 words modulo 2^64 makes the signature
// independent of row order. Only the count and four sums survive the scan.
type labelPrefix [5]uint64

var labelPrefixRegistrationErr = sqlite.RegisterFunction("compozy_label_prefix", &sqlite.FunctionImpl{
	NArgs: 1, Deterministic: true, VolatileArgs: true,
	MakeAggregate: func(sqlite.FunctionContext) (sqlite.AggregateFunction, error) {
		return new(labelPrefix), nil
	},
})

func (p *labelPrefix) add(id string) {
	digest := sha256.Sum256([]byte(id))
	p[0]++
	for i := range 4 {
		p[i+1] += binary.LittleEndian.Uint64(digest[8*i:])
	}
}

func (p *labelPrefix) Step(_ *sqlite.FunctionContext, args []driver.Value) error {
	id, ok := args[0].(string)
	if !ok {
		return errors.New("session label prefix requires a text unit")
	}
	p.add(id)
	return nil
}

func (p *labelPrefix) WindowInverse(*sqlite.FunctionContext, []driver.Value) error {
	return errors.New("session label prefix is an aggregate only")
}

func (p *labelPrefix) WindowValue(*sqlite.FunctionContext) (driver.Value, error) {
	return p.bytes(), nil
}

func (*labelPrefix) Final(*sqlite.FunctionContext) {}

func (p *labelPrefix) bytes() []byte {
	var raw [40]byte
	for i, v := range p {
		binary.LittleEndian.PutUint64(raw[i*8:], v)
	}
	return raw[:]
}

func (p *labelPrefix) signature() string {
	return base64.RawURLEncoding.EncodeToString(p.bytes())
}

// The last anchor and pending exceptions are kept separate until their
// current rank passes the cut. Missing anchors stay pending, so reappearing
// later cannot give them a second slot.
func (p *labelPrefix) resume(
	after *store.SessionCatalogPosition, raw []byte, passed string, guard bool,
) ([]string, error) {
	if after == nil {
		return nil, nil
	}
	var advanced []string
	if err := json.Unmarshal([]byte(passed), &advanced); err != nil {
		return nil, err
	}
	if !guard {
		return advanced, nil
	}
	if len(raw) != 0 {
		if len(raw) != len(p)*8 {
			return nil, errors.New("invalid session label prefix")
		}
		for i := range p {
			p[i] = binary.LittleEndian.Uint64(raw[i*8:])
		}
	}
	if after.LabelPrefix != "" && after.LabelPrefix != p.signature() {
		return nil, store.LabelFailure("stale", nil)
	}
	var pending []string
	for _, id := range append(slices.Clone(after.LabelDisplaced), after.ID) {
		if slices.Contains(advanced, id) {
			p.add(id)
		} else {
			pending = append(pending, id)
		}
	}
	return pending, nil
}
