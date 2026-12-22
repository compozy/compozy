package globaldb

import (
	"errors"
	"os"
	"strings"

	"github.com/compozy/compozy/internal/vault"
)

func (g *VaultRepo) vaultService() (*vault.Service, error) {
	return g.vaultServiceForStore(g)
}

func (g *VaultRepo) vaultServiceForStore(vaultStore vault.Store) (*vault.Service, error) {
	if vaultStore == nil {
		return nil, errors.New("store: vault store is required")
	}
	return vault.NewService(
		vaultStore,
		g.keyProvider,
		vault.WithLookupEnv(lookupVaultEnv),
		vault.WithNow(g.now),
	)
}

func lookupVaultEnv(key string) (string, bool) {
	value, ok := os.LookupEnv(key)
	return value, ok && strings.TrimSpace(value) != ""
}
