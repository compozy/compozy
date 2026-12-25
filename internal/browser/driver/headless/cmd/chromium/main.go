// Command chromium provisions CI runners or verifies the pinned release.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

func main() {
	verify := flag.Bool("verify", false, "Verify all pinned Chromium archives.")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	var err error
	if *verify {
		err = headless.VerifyManifest(ctx)
	} else {
		var path string
		installer := headless.NewInstaller("", "")
		path, err = installer.Install(ctx)
		err = errors.Join(err, installer.Close())
		if err == nil {
			fmt.Println(path)
		}
	}
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
