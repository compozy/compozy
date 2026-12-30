// Command autonomy prints the study cases or scores private captures without network access.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/compozy/compozy/internal/testutil/reviewscore"
)

func main() {
	suite := flag.String("suite", "", "SC-001 or SC-005")
	dir := flag.String("dir", "", "Directory with session exports. Omit to print the corpus.")
	flag.Parse()
	out := json.NewEncoder(os.Stdout)
	out.SetIndent("", "  ")
	if err := run(*suite, *dir, out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(suite, dir string, out *json.Encoder) error {
	if dir == "" {
		cases, err := reviewscore.AutonomyCases(suite)
		if err != nil {
			return err
		}
		return out.Encode(cases)
	}
	report, err := reviewscore.ScoreAutonomy(os.DirFS(dir), suite)
	return errors.Join(err, out.Encode(report))
}
