package outboundpolicy

import (
	"context"
	"net"
	"net/url"
	"strings"
	"time"
)

// PublicWebRead checks the destination before approval. The transport still checks each connection.
func PublicWebRead(ctx context.Context, raw string) bool {
	destination, err := url.Parse(raw)
	if err != nil || strings.Contains(raw, "\\") {
		return false
	}
	destination.Fragment = ""
	target, err := originFromURL(destination)
	if err != nil || IsExplicitLoopbackHost(target.host) {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	dialer := NewDialer(New(false), net.DefaultResolver, nil)
	_, err = dialer.resolveAddresses(ctx, target.host, target.port)
	return err == nil
}
