package chrome

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1" // #nosec G505 -- Chrome derives its key with HMAC-SHA1.
	"crypto/sha256"
	"crypto/subtle"
	"errors"

	"github.com/compozy/compozy/internal/macsec"
)

// Values from the Chromium source, read on 2026-12-23:
// components/os_crypt/async/browser/keychain_key_provider.mm and
// components/os_crypt/async/common/encryptor.cc.
const (
	valueVersion  = "v10"
	keySalt       = "saltysalt"
	keyIterations = 1003
	keySize       = 16
	fixedIV       = "                "
)

// keychainItem is from components/os_crypt/common/keychain_password_mac.mm.
var keychainItem = macsec.Item{Service: "Chrome Safe Storage", Account: "Chrome"}

// emptyKey opens values that Chrome wrote without Keychain access (crbug.com/40055416).
var emptyKey = []byte{
	0xd0, 0xd0, 0xec, 0x9c, 0x7d, 0x77, 0xd4, 0x3a, 0xc5, 0x41, 0x87, 0xfa, 0x48, 0x18, 0xd1, 0x7f,
}

type decrypter []cipher.Block

func newDecrypter(password []byte) (decrypter, error) {
	if len(password) == 0 {
		return nil, errors.New("the key is empty")
	}
	key, err := pbkdf2.Key(sha1.New, string(password), []byte(keySalt), keyIterations, keySize)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	blocks := make(decrypter, 0, 2)
	for _, candidate := range [][]byte{key, emptyKey} {
		block, err := aes.NewCipher(candidate)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, block)
	}
	return blocks, nil
}

func supportedValue(encrypted []byte) bool { return bytes.HasPrefix(encrypted, []byte(valueVersion)) }

// open returns false for a value that Chrome itself drops at its next start.
func (d decrypter) open(host string, encrypted []byte) (string, bool) {
	data := encrypted[len(valueVersion):]
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return "", false
	}
	plain := make([]byte, len(data))
	defer clear(plain)
	for _, block := range d {
		cipher.NewCBCDecrypter(block, []byte(fixedIV)).CryptBlocks(plain, data)
		if value, ok := boundValue(host, plain); ok {
			return value, true
		}
	}
	return "", false
}

// boundValue removes the padding and the SHA-256 of the host, which schema 24 puts before each value.
func boundValue(host string, plain []byte) (string, bool) {
	padding := int(plain[len(plain)-1])
	if padding == 0 || padding > aes.BlockSize {
		return "", false
	}
	content := plain[:len(plain)-padding]
	for _, value := range plain[len(content):] {
		if int(value) != padding {
			return "", false
		}
	}
	bound := sha256.Sum256([]byte(host))
	if len(content) < len(bound) || subtle.ConstantTimeCompare(content[:len(bound)], bound[:]) != 1 {
		return "", false
	}
	return string(content[len(bound):]), true
}
