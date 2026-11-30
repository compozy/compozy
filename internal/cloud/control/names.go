// SPDX-License-Identifier: FSL-1.1-MIT

package control

import "github.com/compozy/compozy/internal/remoteproto"

func normalizeName(value string) (string, error) {
	name, ok := remoteproto.NormalizeName(value)
	if !ok {
		return "", ErrInvalidInput
	}
	return name, nil
}
