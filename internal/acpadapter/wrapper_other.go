//go:build !unix

package acpadapter

import "errors"

// WrapperPrefix leaves the configured npx command intact on systems without exec.
func WrapperPrefix() ([]string, error) {
	return nil, errors.New("managed adapter wrappers require process replacement")
}

// ExecAfterSetup has no helper mode on these systems.
func ExecAfterSetup([]string) error { return nil }
