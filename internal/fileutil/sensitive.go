package fileutil

import (
	"path/filepath"
	"strings"
)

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

// Sensitive reports whether a file name or its parent and name match a credential file pattern.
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
