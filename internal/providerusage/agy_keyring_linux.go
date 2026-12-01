package providerusage

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/godbus/dbus/v5"
	ss "github.com/zalando/go-keyring/secret_service"
)

const (
	agyKeyringBackgroundTimeout = 2 * time.Second
	agyKeyringExplicitTimeout   = 10 * time.Second
)

type agyLinuxKeyring struct{}

func defaultAgyKeychain() KeychainReader { return agyLinuxKeyring{} }

func (agyLinuxKeyring) Read(ctx context.Context, service, account string, interactive bool) ([]byte, error) {
	timeout := agyKeyringBackgroundTimeout
	if interactive {
		timeout = agyKeyringExplicitTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	data, err := readAgySecretService(ctx, service, account)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, context.DeadlineExceeded
	}
	if busErr, ok := errors.AsType[dbus.Error](err); ok && busErr.Name == "org.freedesktop.Secret.Error.IsLocked" {
		return nil, os.ErrPermission
	}
	return data, err
}

func readAgySecretService(ctx context.Context, service, account string) ([]byte, error) {
	conn, err := dbus.SessionBusPrivateNoAutoStartup(dbus.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := conn.Auth(nil); err != nil {
		return nil, err
	}
	if err := conn.Hello(); err != nil {
		return nil, err
	}
	return lookupAgySecret(ctx, &ss.SecretService{Conn: conn}, service, account)
}
