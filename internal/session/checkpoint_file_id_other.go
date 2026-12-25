//go:build !unix && !windows

package session

func checkoutFileID(string) (string, error) {
	return "", ErrRewindCheckoutUnavailable
}
