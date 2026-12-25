package projectfiles

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/fileutil"
)

func ValidatePath(path string) error {
	if err := validateLiteralPath(path); err != nil {
		return err
	}
	// Git names are literal. Check a decoded copy for traversal without changing the name.
	if decoded, err := url.PathUnescape(path); err == nil && decoded != path {
		return validateLiteralPath(decoded)
	}
	return nil
}

func validateLiteralPath(path string) error {
	if len(path) > 1024 || !utf8.ValidString(path) ||
		strings.ContainsAny(path, "\\\x00") ||
		filepath.IsAbs(path) {
		return ErrInvalidPath
	}
	for part := range strings.SplitSeq(path, "/") {
		if part == ".." || strings.EqualFold(part, ".git") ||
			(runtime.GOOS == "windows" && strings.HasSuffix(part, " ")) {
			return ErrInvalidPath
		}
	}
	return nil
}

// sensitivePatterns names each credential file in lowercase. A pattern with a folder also compares the folder
// that holds the file. The list leaves out names that often hold no secret, such as config.json and secrets.yaml.
// Keep it equal to the list of the desktop shell in desktop/src/product/file-open-policy.ts.
var sensitivePatterns = []string{
	"*.env", ".env.*", ".envrc", ".dev.vars",
	"*.pem", "*.key", "*.p12", "*.pfx", "*.ppk", "*.jks", "*.keystore", "*.kdbx",
	"id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*",
	".npmrc", ".pypirc", ".netrc", ".git-credentials", ".pgpass", ".my.cnf", ".htpasswd", ".vault-token",
	"credentials.json", "application_default_credentials.json", "client_secret_*.json",
	"service-account*.json", "serviceaccountkey.json", "*firebase-adminsdk*.json",
	"*.tfvars", "*.tfvars.json", "*.tfstate", "*.tfstate.*backup", ".terraformrc",
	"kubeconfig", ".kube/config", ".aws/credentials", ".docker/config.json",
	".cargo/credentials", ".cargo/credentials.toml", ".gem/credentials",
}

// Sensitive reports whether the name of a file, or its folder and name, shows that it holds credentials.
func Sensitive(path string) bool {
	path = strings.ToLower(filepath.ToSlash(path))
	name := filepath.Base(path)
	if name == ".env.example" || name == ".env.sample" || name == ".env.template" {
		return false
	}
	folderAndName := filepath.Base(filepath.Dir(path)) + "/" + name
	for _, pattern := range sensitivePatterns {
		candidate := name
		if strings.Contains(pattern, "/") {
			candidate = folderAndName
		}
		if match, err := filepath.Match(pattern, candidate); err == nil && match {
			return true
		}
	}
	return false
}
func resolvePath(root Root, path string) (string, bool, error) {
	if err := ValidatePath(path); err != nil {
		return "", false, err
	}
	if info, err := os.Stat(root.AbsPath); err != nil || !info.IsDir() {
		return "", false, ErrRootUnavailable
	}
	canonicalRoot, err := filepath.EvalSymlinks(root.AbsPath)
	if err != nil {
		return "", false, ErrRootUnavailable
	}
	// Tree and Git names are filesystem identities, including edge whitespace.
	target, err := filepath.EvalSymlinks(filepath.Join(root.AbsPath, filepath.FromSlash(path)))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, ErrNotFound
		}
		return "", false, ErrPathDenied
	}
	contained, err := fileutil.PathWithinRoot(canonicalRoot, target)
	if err != nil || !contained {
		return "", false, ErrPathOutsideRoot
	}
	rel, err := filepath.Rel(canonicalRoot, target)
	if err != nil {
		return "", false, ErrPathOutsideRoot
	}
	if err := ValidatePath(filepath.ToSlash(rel)); err != nil {
		return "", false, ErrPathDenied
	}
	return rel, Sensitive(path) || Sensitive(rel), nil
}
