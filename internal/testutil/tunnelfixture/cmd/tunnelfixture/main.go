// Command tunnelfixture serves a computer tunnel fixture for the mobile bridge interop tests (IT-031).
//
// It prints one JSON line with the origin, pin, computer ID, and static grant, writes the same JSON to
// -out when set, and serves until SIGINT or SIGTERM.
package main

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil/tunnelfixture"
)

type manifest struct {
	Origin     string `json:"origin"`
	Pin        string `json:"pin"`
	ComputerID string `json:"computer_id"`
	Grant      string `json:"grant"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "tunnelfixture:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, output io.Writer) error {
	flags := flag.NewFlagSet("tunnelfixture", flag.ContinueOnError)
	listen := flags.String("listen", "127.0.0.1:0", "address to listen on")
	computer := flags.String("computer", "cmp_ci_fixture", "computer ID in the descriptor")
	grant := flags.String("grant", "", "static grant that mint accepts; empty generates one")
	out := flags.String("out", "", "file that receives the JSON manifest")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *grant == "" {
		*grant = "ci-grant-" + rand.Text()
	}
	fixture, err := tunnelfixture.New(tunnelfixture.Options{
		ComputerID: remoteproto.ComputerID(*computer), StaticGrant: *grant,
	})
	if err != nil {
		return err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", *listen)
	if err != nil {
		return err
	}
	data, err := json.Marshal(manifest{
		Origin: "http://" + listener.Addr().String(), Pin: fixture.Pin, ComputerID: *computer, Grant: *grant,
	})
	if err != nil {
		return err
	}
	if *out != "" {
		if err := os.WriteFile(*out, data, 0o600); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(output, string(data)); err != nil {
		return err
	}
	server := &http.Server{Handler: fixture.Handler(), ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		return err
	}
	if err := <-served; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
