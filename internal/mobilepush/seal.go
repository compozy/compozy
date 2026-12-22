package mobilepush

import (
	"encoding/json/v2"
	"fmt"

	"github.com/go-jose/go-jose/v4"

	"github.com/compozy/compozy/internal/remoteproto"
)

// Seal encrypts the payload for one phone push key: JWE compact, ECDH-ES with A256GCM, kid = key thumbprint.
func Seal(key remoteproto.PushKey, payload remoteproto.PushPayload) (string, error) {
	public, err := key.ECDSA()
	if err != nil {
		return "", fmt.Errorf("mobilepush: push key: %w", err)
	}
	kid, err := key.Thumbprint()
	if err != nil {
		return "", fmt.Errorf("mobilepush: push key thumbprint: %w", err)
	}
	encrypter, err := jose.NewEncrypter(jose.A256GCM, jose.Recipient{
		Algorithm: jose.ECDH_ES, Key: public, KeyID: kid,
	}, nil)
	if err != nil {
		return "", fmt.Errorf("mobilepush: encrypter: %w", err)
	}
	plaintext, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("mobilepush: encode payload: %w", err)
	}
	object, err := encrypter.Encrypt(plaintext)
	if err != nil {
		return "", fmt.Errorf("mobilepush: encrypt: %w", err)
	}
	return object.CompactSerialize()
}
