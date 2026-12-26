package chrome

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/compozy/compozy/internal/macsec"
)

// Browser is an application that keeps its cookies in the format of Chrome.
type Browser struct {
	app    string
	folder string
	// item has the password of the cookie key.
	item macsec.Item
	// ownOrder says that the browser shows its profiles in the order of profile.profiles_order. The names in the
	// profile list can differ from the names that it shows, so the order identifies a profile.
	ownOrder bool
}

// GoogleChrome uses the item of components/os_crypt/common/keychain_password_mac.mm.
func GoogleChrome() Browser {
	return Browser{
		app: "Google Chrome.app", folder: filepath.Join("Google", "Chrome"),
		item: macsec.Item{Service: "Chrome Safe Storage", Account: "Chrome"},
	}
}

// Dia is the browser of The Browser Company. The names come from Dia 1.62.2.
func Dia() Browser {
	return Browser{
		app: "Dia.app", folder: filepath.Join("Dia", "User Data"),
		item:     macsec.Item{Service: "Dia Safe Storage", Account: "Dia"},
		ownOrder: true,
	}
}

// UserDataDir returns the folder with the profiles of a user on macOS.
func (b Browser) UserDataDir(home string) string {
	return filepath.Join(home, "Library", "Application Support", b.folder)
}

// Installed says if the application is present. It reads nothing in the folder of the browser.
func (b Browser) Installed(home string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	for _, folder := range []string{"/Applications", filepath.Join(home, "Applications")} {
		if info, err := os.Stat(filepath.Join(folder, b.app)); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}
