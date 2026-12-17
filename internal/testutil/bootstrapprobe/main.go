package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(os.Stdin, os.Stdout); err != nil {
		// Best-effort stderr diagnostic before exiting with failure status.
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func run(in io.Reader, out io.Writer) error {
	if _, err := fmt.Fprintln(out, "ready"); err != nil {
		return fmt.Errorf("bootstrapprobe: write ready marker: %w", err)
	}
	reader := bufio.NewReader(in)
	if _, err := reader.ReadString('\n'); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("bootstrapprobe: wait for probe command: %w", err)
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("bootstrapprobe: resolve executable path: %w", err)
	}
	if _, err := fmt.Fprintln(out, executable); err != nil {
		return fmt.Errorf("bootstrapprobe: write executable path: %w", err)
	}
	return nil
}
