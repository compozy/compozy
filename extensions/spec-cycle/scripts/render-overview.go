//go:build ignore

package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	speccycle "github.com/compozy/compozy/extensions/spec-cycle"
)

func main() {
	dir := flag.String("dir", "", "Absolute spec directory")
	reviewed := flag.Bool("summary-reviewed", false, "Accept the current source documents")
	flag.Parse()
	absolute, err := filepath.Abs(*dir)
	if err == nil && *dir != "" {
		var result speccycle.OverviewResult
		result, err = speccycle.RenderOverview(context.Background(), absolute, absolute, *reviewed)
		if err == nil {
			err = json.NewEncoder(os.Stdout).Encode(result)
		}
	} else if err == nil {
		err = fmt.Errorf("set -dir to the spec directory")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
