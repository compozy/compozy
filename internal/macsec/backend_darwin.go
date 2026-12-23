//go:build darwin

package macsec

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	securityFramework = "/System/Library/Frameworks/Security.framework/Security"
	coreFoundation    = "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"

	// Requirement of the daemon in the desktop package. It names no version, so it is valid after an update.
	daemonRequirement = `identifier "compozy" and anchor apple generic` +
		` and certificate 1[field.1.2.840.113635.100.6.2.6]` +
		` and certificate leaf[field.1.2.840.113635.100.6.1.13]` +
		` and certificate leaf[subject.OU] = "B652LX5VLB"`

	utf8Encoding   = 0x08000100 // kCFStringEncodingUTF8
	unlockedStatus = 1          // kSecUnlockStateStatus
)

// Result codes from Security/SecBase.h.
const (
	statusSuccess               = 0
	statusUserCanceled          = -128
	statusNotAvailable          = -25291
	statusAuthFailed            = -25293
	statusNoSuchKeychain        = -25294
	statusDuplicateItem         = -25299
	statusItemNotFound          = -25300
	statusNoDefaultKeychain     = -25307
	statusInteractionNotAllowed = -25308
	statusInteractionRequired   = -25315
)

// framework holds the C functions. Security/SecKeychain.h and SecCode.h own the signatures.
type framework struct {
	setInteraction func(allowed uint8) int32
	findPassword   func(
		keychains uintptr, serviceLen uint32, service []byte, accountLen uint32, account []byte,
		secretLen *uint32, secret *unsafe.Pointer, item *uintptr,
	) int32
	addPassword func(
		keychain uintptr, serviceLen uint32, service []byte, accountLen uint32, account []byte,
		secretLen uint32, secret []byte, item *uintptr,
	) int32
	copyContent    func(item uintptr, class, attributes uintptr, length *uint32, data *unsafe.Pointer) int32
	freeContent    func(attributes uintptr, data unsafe.Pointer) int32
	copyKeychain   func(item uintptr, keychain *uintptr) int32
	keychainStatus func(keychain uintptr, status *uint32) int32
	deleteItem     func(item uintptr) int32
	copySelf       func(flags uint32, code *uintptr) int32
	newRequirement func(text uintptr, flags uint32, requirement *uintptr) int32
	checkValidity  func(code uintptr, flags uint32, requirement uintptr) int32
	newString      func(allocator uintptr, text string, encoding uint32) uintptr
	release        func(ref uintptr)
}

type darwinBackend struct {
	load        func() (*framework, error)
	interaction bool // the System lock guards it
}

var _ Backend = (*darwinBackend)(nil)

func newBackend() Backend { return &darwinBackend{load: sync.OnceValues(loadFramework)} }

func loadFramework() (*framework, error) {
	f := &framework{}
	for _, library := range []struct {
		path    string
		symbols map[string]any
	}{
		{securityFramework, map[string]any{
			"SecKeychainSetUserInteractionAllowed": &f.setInteraction,
			"SecKeychainFindGenericPassword":       &f.findPassword,
			"SecKeychainAddGenericPassword":        &f.addPassword,
			"SecKeychainItemCopyContent":           &f.copyContent,
			"SecKeychainItemFreeContent":           &f.freeContent,
			"SecKeychainItemCopyKeychain":          &f.copyKeychain,
			"SecKeychainGetStatus":                 &f.keychainStatus,
			"SecKeychainItemDelete":                &f.deleteItem,
			"SecCodeCopySelf":                      &f.copySelf,
			"SecRequirementCreateWithString":       &f.newRequirement,
			"SecCodeCheckValidity":                 &f.checkValidity,
		}},
		{coreFoundation, map[string]any{
			"CFStringCreateWithCString": &f.newString,
			"CFRelease":                 &f.release,
		}},
	} {
		handle, err := purego.Dlopen(library.path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return nil, fmt.Errorf("%w: load %s: %w", ErrUnsupported, library.path, err)
		}
		for name, target := range library.symbols {
			address, err := purego.Dlsym(handle, name)
			if err != nil {
				return nil, fmt.Errorf("%w: find %s: %w", ErrUnsupported, name, err)
			}
			purego.RegisterFunc(target, address)
		}
	}
	return f, nil
}

func (b *darwinBackend) SetInteraction(allowed bool) error {
	f, err := b.load()
	if err != nil {
		return err
	}
	var value uint8
	if allowed {
		value = 1
	}
	if status := f.setInteraction(value); status != statusSuccess {
		return fmt.Errorf("macsec: set the keychain interaction: status %d", status)
	}
	b.interaction = allowed
	return nil
}

func (b *darwinBackend) Read(item Item) ([]byte, error) {
	f, err := b.load()
	if err != nil {
		return nil, err
	}
	ref, err := b.find(f, item)
	if err != nil {
		return nil, err
	}
	defer f.release(ref)
	// The unlock dialog and the access dialog are two prompts. A locked keychain must open neither.
	if err := b.requireUnlocked(f, ref); err != nil {
		return nil, err
	}
	var length uint32
	var data unsafe.Pointer
	if status := f.copyContent(ref, 0, 0, &length, &data); status != statusSuccess {
		return nil, b.failure("read the keychain item", status)
	}
	if data == nil {
		return []byte{}, nil
	}
	content := unsafe.Slice((*byte)(data), length)
	secret := append([]byte(nil), content...)
	clear(content)
	if status := f.freeContent(0, data); status != statusSuccess {
		clear(secret)
		return nil, b.failure("free the keychain item content", status)
	}
	return secret, nil
}

func (b *darwinBackend) Create(item Item, secret []byte) error {
	f, err := b.load()
	if err != nil {
		return err
	}
	if err := b.requireUnlocked(f, 0); err != nil {
		return err
	}
	service, account := []byte(item.Service), []byte(item.Account)
	status := f.addPassword(0, size(service), service, size(account), account, size(secret), secret, nil)
	if status != statusSuccess {
		return b.failure("create the keychain item", status)
	}
	return nil
}

func (b *darwinBackend) Delete(item Item) error {
	f, err := b.load()
	if err != nil {
		return err
	}
	ref, err := b.find(f, item)
	if err != nil {
		return err
	}
	defer f.release(ref)
	if err := b.requireUnlocked(f, ref); err != nil {
		return err
	}
	if status := f.deleteItem(ref); status != statusSuccess {
		return b.failure("delete the keychain item", status)
	}
	return nil
}

func (b *darwinBackend) VerifySelf() error {
	f, err := b.load()
	if err != nil {
		return err
	}
	text := f.newString(0, daemonRequirement, utf8Encoding)
	if text == 0 {
		return errors.New("macsec: create the requirement text")
	}
	defer f.release(text)
	var requirement uintptr
	if status := f.newRequirement(text, 0, &requirement); status != statusSuccess {
		return fmt.Errorf("macsec: compile the CompozyOS requirement: status %d", status)
	}
	defer f.release(requirement)
	var code uintptr
	if status := f.copySelf(0, &code); status != statusSuccess {
		return fmt.Errorf("macsec: read the code of this process: status %d", status)
	}
	defer f.release(code)
	if status := f.checkValidity(code, 0, requirement); status != statusSuccess {
		return fmt.Errorf("%w: status %d", ErrUntrusted, status)
	}
	return nil
}

func size(data []byte) uint32 {
	// #nosec G115 -- a keychain name or secret is far below 4 GiB.
	return uint32(len(data))
}

// find reads no secret, so macOS needs no permission for it.
func (b *darwinBackend) find(f *framework, item Item) (uintptr, error) {
	service, account := []byte(item.Service), []byte(item.Account)
	var ref uintptr
	status := f.findPassword(0, size(service), service, size(account), account, nil, nil, &ref)
	if status != statusSuccess {
		return 0, b.failure("find the keychain item", status)
	}
	return ref, nil
}

// requireUnlocked checks the keychain of ref, or the default keychain if ref is 0.
func (b *darwinBackend) requireUnlocked(f *framework, ref uintptr) error {
	var keychain uintptr
	if ref != 0 {
		if status := f.copyKeychain(ref, &keychain); status != statusSuccess {
			return b.failure("find the keychain of the item", status)
		}
		defer f.release(keychain)
	}
	var state uint32
	if status := f.keychainStatus(keychain, &state); status != statusSuccess {
		return b.failure("read the keychain state", status)
	}
	if state&unlockedStatus == 0 {
		return ErrLocked
	}
	return nil
}

func (b *darwinBackend) failure(operation string, status int32) error {
	var kind error
	switch status {
	case statusItemNotFound:
		kind = ErrNotFound
	case statusDuplicateItem:
		kind = ErrExists
	case statusInteractionNotAllowed, statusInteractionRequired:
		kind = ErrInteractionRequired
	case statusUserCanceled, statusAuthFailed:
		// Without interaction, macOS uses the same codes for an access that needs a prompt.
		kind = ErrInteractionRequired
		if b.interaction {
			kind = ErrDenied
		}
	case statusNotAvailable, statusNoSuchKeychain, statusNoDefaultKeychain:
		// The keychain can come back, so the caller must not treat its items as lost.
		kind = ErrLocked
	default:
		return fmt.Errorf("macsec: %s: status %d", operation, status)
	}
	return fmt.Errorf("%w: %s: status %d", kind, operation, status)
}
