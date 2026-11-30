package providerusage

import (
	"context"
	"errors"
	"os"
	"slices"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/zalando/go-keyring"
	ss "github.com/zalando/go-keyring/secret_service"
)

const (
	agyKeyringBackgroundTimeout = 2 * time.Second
	agyKeyringExplicitTimeout   = 10 * time.Second
	secretServiceName           = "org.freedesktop.secrets"
	secretServicePath           = "/org/freedesktop/secrets"
	secretServiceAPI            = "org.freedesktop.Secret.Service"
	secretCollectionAPI         = "org.freedesktop.Secret.Collection"
	dbusGetProperty             = "org.freedesktop.DBus.Properties.Get"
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
	return lookupAgySecret(ctx, conn, service, account)
}

// Use go-keyring's lookup and secret format without its interactive Unlock calls.
func lookupAgySecret(ctx context.Context, conn *dbus.Conn, service, account string) ([]byte, error) {
	backend := conn.Object(secretServiceName, secretServicePath)
	var collections dbus.Variant
	err := backend.CallWithContext(ctx, dbusGetProperty, 0,
		secretServiceAPI, "Collections").Store(&collections)
	if err != nil {
		return nil, err
	}
	login := dbus.ObjectPath(secretServicePath + "/collection/login")
	collection := dbus.ObjectPath(secretServicePath + "/aliases/default")
	if paths, ok := collections.Value().([]dbus.ObjectPath); ok && slices.Contains(paths, login) {
		collection = login
	}
	collectionObject := conn.Object(secretServiceName, collection)
	// Some backends return no matches when the collection is locked.
	var lockState dbus.Variant
	if err := collectionObject.CallWithContext(ctx, dbusGetProperty, 0, secretCollectionAPI, "Locked").
		Store(&lockState); err != nil {
		return nil, err
	}
	locked, ok := lockState.Value().(bool)
	if !ok {
		return nil, errors.New("invalid Secret Service collection lock state")
	}
	if locked {
		return nil, os.ErrPermission
	}
	store := ss.SecretService{Conn: conn}
	items, err := store.SearchItems(collectionObject, map[string]string{
		"service": service, "username": account,
	})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, keyring.ErrNotFound
	}
	// The private D-Bus connection owns the Secret Service session.
	var output dbus.Variant
	var session dbus.ObjectPath
	err = backend.CallWithContext(ctx, secretServiceAPI+".OpenSession", 0, "plain", dbus.MakeVariant("")).
		Store(&output, &session)
	if err != nil {
		return nil, err
	}
	secret, err := store.GetSecret(items[0], session)
	if err != nil {
		return nil, err
	}
	return secret.Value, nil
}
