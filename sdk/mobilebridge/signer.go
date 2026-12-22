package mobilebridge

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/json/v2"
	"io"
	"math/big"

	"github.com/compozy/compozy/internal/remoteproto"
)

// Signer is implemented in Swift and Kotlin with a non-exportable P-256 key
// (Secure Enclave or Android Keystore).
type Signer interface {
	// PublicJWK returns the public key as a JSON JWK: {"kty":"EC","crv":"P-256","x":…,"y":…}.
	PublicJWK() string
	// SignES256 returns a raw r||s signature (64 bytes) over the SHA-256 digest.
	// An ASN.1 DER signature is also accepted.
	SignES256(digest []byte) ([]byte, error)
}

const rawSignatureSize = 64

type ecdsaSignature struct{ R, S *big.Int }

// signerAdapter implements crypto.Signer over a native Signer, so remoteproto.BuildDPoP and
// BuildTunnelDPoP build every proof unchanged.
type signerAdapter struct {
	native Signer
	public *ecdsa.PublicKey
}

var _ crypto.Signer = (*signerAdapter)(nil)

func newSignerAdapter(native Signer) (*signerAdapter, error) {
	if native == nil {
		return nil, failure(CodeSignerInvalid, "The device signer is missing.")
	}
	var jwk remoteproto.JWK
	if err := json.Unmarshal([]byte(native.PublicJWK()), &jwk); err != nil {
		return nil, failure(CodeSignerInvalid, "The device public key is not a JWK.")
	}
	key, err := jwk.PublicKey()
	if err != nil {
		return nil, failure(CodeSignerInvalid, "The device public key is not a P-256 signing key.")
	}
	public, ok := key.(*ecdsa.PublicKey)
	if !ok {
		return nil, failure(CodeSignerInvalid, "The device public key is not a P-256 signing key.")
	}
	return &signerAdapter{native: native, public: public}, nil
}

func (a *signerAdapter) Public() crypto.PublicKey { return a.public }

// Sign asks native code for a signature over digest and returns it as ASN.1 DER.
// It verifies the signature with the public key, so a wrong native key fails here.
func (a *signerAdapter) Sign(_ io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	if (opts != nil && opts.HashFunc() != crypto.SHA256) || len(digest) != sha256.Size {
		return nil, failure(CodeSignerInvalid, "The device signer accepts only SHA-256 digests.")
	}
	signature, err := a.native.SignES256(digest)
	if err != nil {
		return nil, failure(CodeSignerInvalid, err.Error())
	}
	parts, ok := parseSignature(signature)
	if !ok || !ecdsa.Verify(a.public, digest, parts.R, parts.S) {
		return nil, failure(CodeSignerInvalid, "The device signature does not verify.")
	}
	der, err := asn1.Marshal(parts)
	if err != nil {
		return nil, failure(CodeSignerInvalid, err.Error())
	}
	return der, nil
}

// parseSignature accepts a raw r||s signature or an ASN.1 DER signature.
func parseSignature(signature []byte) (ecdsaSignature, bool) {
	var parts ecdsaSignature
	if len(signature) == rawSignatureSize {
		parts.R = new(big.Int).SetBytes(signature[:rawSignatureSize/2])
		parts.S = new(big.Int).SetBytes(signature[rawSignatureSize/2:])
	} else if rest, err := asn1.Unmarshal(signature, &parts); err != nil || len(rest) != 0 {
		return ecdsaSignature{}, false
	}
	if parts.R == nil || parts.S == nil || parts.R.Sign() <= 0 || parts.S.Sign() <= 0 ||
		parts.R.BitLen() > 256 || parts.S.BitLen() > 256 {
		return ecdsaSignature{}, false
	}
	return parts, true
}
