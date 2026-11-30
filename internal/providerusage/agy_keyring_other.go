//go:build !linux

package providerusage

import (
	"context"
	"runtime"

	"github.com/zalando/go-keyring"
)

func defaultAgyKeychain() KeychainReader {
	if runtime.GOOS == windowsPlatform {
		return agyWindowsKeyring{}
	}
	return defaultClaudeKeychain()
}

type agyWindowsKeyring struct{}

func (agyWindowsKeyring) Read(ctx context.Context, service, account string, _ bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	secret, err := keyring.Get(service, account)
	if err != nil {
		return nil, err
	}
	return []byte(secret), nil
}
