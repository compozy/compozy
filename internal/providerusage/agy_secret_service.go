package providerusage

import (
	"context"
	"errors"
	"os"
	"slices"

	"github.com/godbus/dbus/v5"
	"github.com/zalando/go-keyring"
	ss "github.com/zalando/go-keyring/secret_service"
)

const (
	secretServiceName   = "org.freedesktop.secrets"
	secretServicePath   = "/org/freedesktop/secrets"
	secretServiceAPI    = "org.freedesktop.Secret.Service"
	secretCollectionAPI = "org.freedesktop.Secret.Collection"
	dbusGetProperty     = "org.freedesktop.DBus.Properties.Get"
)

type agySecretService interface {
	Object(string, dbus.ObjectPath) dbus.BusObject
	SearchItems(dbus.BusObject, any) ([]dbus.ObjectPath, error)
	GetSecret(dbus.ObjectPath, dbus.ObjectPath) (*ss.Secret, error)
}

// Use go-keyring's lookup and secret format without its interactive Unlock calls.
func lookupAgySecret(ctx context.Context, store agySecretService, service, account string) ([]byte, error) {
	backend := store.Object(secretServiceName, secretServicePath)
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
	collectionObject := store.Object(secretServiceName, collection)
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
