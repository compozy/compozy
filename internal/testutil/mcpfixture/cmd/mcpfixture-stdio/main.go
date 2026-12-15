package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/testutil/mcpfixture"
)

func main() {
	profile := flag.String("profile", string(mcpfixture.ProfileModern2026), "fixture profile")
	startMarker := flag.String("start-marker", "", "optional file path appended with a start line on launch")
	flag.Parse()

	if err := run(strings.TrimSpace(*profile), strings.TrimSpace(*startMarker)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func run(profileName, startMarker string) error {
	if startMarker != "" {
		if err := appendStartMarker(startMarker); err != nil {
			return err
		}
	}
	fixture, err := mcpfixture.New(mcpfixture.Profile(profileName))
	if err != nil {
		return err
	}
	return fixture.RunStdio(context.Background(), os.Stdin, os.Stdout)
}

func appendStartMarker(path string) (err error) {
	cleaned := filepath.Clean(path)
	root, err := os.OpenRoot(filepath.Dir(cleaned))
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, root.Close())
	}()
	file, err := root.OpenFile(filepath.Base(cleaned), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.WriteString("start\n")
	return errors.Join(writeErr, file.Close())
}
