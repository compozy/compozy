// Package headless manages the local Chromium binary and its debugging pipes.
package headless

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const Version = "158.0.8127.88"

type archive struct {
	platform string
	size     int64
	sha256   string
}

var archives = map[string]archive{
	"linux/amd64":   {"linux64", 132_091_593, "63401333cc587645bfaeea7f0c90958b327d249251e23954a47f30112ca23d5b"},
	"linux/arm64":   {"linux-arm64", 129_942_265, "9f89b7ef6574e4bbf6ddda9f17f1fab5626e93d6f7d852653232d0d3554df975"},
	"darwin/arm64":  {"mac-arm64", 105_060_087, "69320f6869c4defbbdac8b8fa83aef65dc63975e83bbd06899b75dbea5c464b3"},
	"darwin/amd64":  {"mac-x64", 112_314_759, "dc1ac31965cb2ec7794aed8c66127aceea304ae15353cd56fc4b8bde44091548"},
	"windows/amd64": {"win64", 127_879_225, "e935ea2d4633495b5e9ab7bc66bcd982806329c0ee9ecbafc1ac9596a3b34cdb"},
}

func (a archive) url() string {
	return "https://storage.googleapis.com/chrome-for-testing-public/" + Version + "/" +
		a.platform + "/chrome-headless-shell-" + a.platform + ".zip"
}

func (a archive) binary() string {
	if a.platform == "win64" {
		return "chrome-headless-shell.exe"
	}
	return "chrome-headless-shell"
}

// VerifyManifest verifies live archive bytes because the feed only supplies URLs.
func VerifyManifest(ctx context.Context) (err error) {
	client := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"https://googlechromelabs.github.io/chrome-for-testing/"+Version+".json",
		http.NoBody,
	)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("manifest HTTP status %d", resp.StatusCode)
	}
	var feed struct {
		Version   string `json:"version"`
		Downloads struct {
			Shell []struct {
				Platform string `json:"platform"`
				URL      string `json:"url"`
			} `json:"chrome-headless-shell"`
		} `json:"downloads"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&feed); err != nil {
		return err
	}
	if feed.Version != Version {
		return fmt.Errorf("unexpected manifest version %q", feed.Version)
	}
	urls := map[string]string{}
	for _, entry := range feed.Downloads.Shell {
		urls[entry.Platform] = entry.URL
	}
	for _, a := range archives {
		if urls[a.platform] != a.url() {
			return fmt.Errorf("unexpected archive URL for %s", a.platform)
		}
		if err := fetchArchive(ctx, client, a, a.url(), io.Discard); err != nil {
			return fmt.Errorf("verify %s: %w", a.platform, err)
		}
	}
	return nil
}
