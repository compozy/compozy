//go:build !darwin

package macsec

type unsupportedBackend struct{}

var _ Backend = unsupportedBackend{}

func newBackend() Backend { return unsupportedBackend{} }

func (unsupportedBackend) SetInteraction(bool) error { return ErrUnsupported }
func (unsupportedBackend) Read(Item) ([]byte, error) { return nil, ErrUnsupported }
func (unsupportedBackend) Create(Item, []byte) error { return ErrUnsupported }
func (unsupportedBackend) Delete(Item) error         { return ErrUnsupported }
func (unsupportedBackend) VerifySelf() error         { return ErrUnsupported }
