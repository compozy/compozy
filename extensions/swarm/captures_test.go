package swarm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/extensionassets"
	"github.com/compozy/compozy/internal/store"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func TestMessageCaptures(t *testing.T) {
	t.Parallel()
	t.Run("Should accept legacy capture counts and collect abandoned files", testCaptureUpgradeCompatibility)
	for _, reason := range []string{"outside_root", "not_image", "too_large", "storage_full", "not_found"} {
		t.Run("Should reject "+reason+" without storing the message [UT-030]", func(t *testing.T) {
			t.Parallel()
			c, id, _ := messageFixture(t, "api")
			c = memberCall(c, "api")
			c.workspaceRoot = t.TempDir()
			path := rejectedCaptureFixture(t, c, id, reason)
			before := number(t, c.db, "SELECT COUNT(*) FROM messages")
			in := postInput{Text: "Evidence", RequestID: "capture", Captures: []captureInput{{Path: path}}}
			_, err := post(t.Context(), c, in)
			wantCode(t, err, "capture_rejected")
			rpc, ok := errors.AsType[*sdk.RPCError](err)
			var payload struct {
				Details struct {
					Reason string `json:"reason"`
					Limit  int    `json:"limit"`
				} `json:"details"`
			}
			limits := map[string]int{"too_large": extensionassets.MaxImageBytes, "storage_full": captureCapacity}
			if !ok || json.Unmarshal(rpc.Data, &payload) != nil || payload.Details.Reason != reason ||
				payload.Details.Limit != limits[reason] {
				t.Fatalf("capture rejection = %v, want reason %s and limit %d", err, reason, limits[reason])
			}
			if got := number(t, c.db, "SELECT COUNT(*) FROM messages"); got != before {
				t.Fatalf("message count = %d, want %d", got, before)
			}
			in.Captures = nil
			requirePost(t, c, in)
		})
	}
	t.Run("Should retain an immutable copy and 480 pixel thumbnail for a done message [UT-030]",
		testCaptureFromWorkingCopy)
	t.Run("Should discard unreferenced blobs after a partial registration failure", testCaptureRegistrationFailure)
	t.Run(
		"Should let reads proceed during registration and release assets if the post can no longer commit",
		testCaptureCommitFence,
	)
	t.Run("Should preserve legacy encoded caption and series with upgrade warnings", testCaptureLimits)
	t.Run("Should name a capture series from its caption when the caller omits it", testCaptureSeriesDefault)
	t.Run("Should create a thumbnail from the first animated WebP frame", testAnimatedWebPCapture)
}

func testCaptureCommitFence(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api")
	c = memberCall(c, "api")
	c.workspaceRoot = t.TempDir()
	writeCapturePNG(t, filepath.Join(c.workspaceRoot, "capture.png"), 40, 30)
	assets := newCaptureTestHost(t, &c, host)
	arrived, proceed := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	assets.beforeRegister = func(ctx context.Context) error {
		close(arrived)
		select {
		case <-proceed:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	result := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, err := post(ctx, c, postInput{Text: "Evidence", RequestID: "fenced-capture",
			Captures: []captureInput{{Path: "capture.png"}}})
		result <- err
	}()
	defer func() {
		cancel()
		<-done
	}()
	select {
	case <-arrived:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := read(ctx, c, readInput{}); err != nil {
		t.Fatalf("read during capture registration = %v", err)
	}
	applySQL(t, c.db, "UPDATE members SET state = 'retired' WHERE name = 'api'")
	close(proceed)
	select {
	case err := <-result:
		wantCode(t, err, "not_a_participant")
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if assets.lastAsset == "" {
		t.Fatal("capture was never registered")
	}
	if _, _, err := assets.scope.Read(assets.lastAsset); !errors.Is(err, extensionassets.ErrNotFound) {
		t.Fatalf("rejected post kept the registered asset: %v", err)
	}
}

func testCaptureLimits(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t)
	c.workspaceRoot = t.TempDir()
	writeCapturePNG(t, filepath.Join(c.workspaceRoot, "metadata.png"), 24, 24)
	newCaptureTestHost(t, &c, host)
	caption := string(bytes.Repeat([]byte("é"), maxReadBytes))
	series := string(bytes.Repeat([]byte("é"), maxSeriesBytes/2+1))
	body := string(bytes.Repeat([]byte("x"), 16*1024))
	result := requirePost(t, c, postInput{Text: body, RequestID: "large-metadata", Captures: []captureInput{
		{Path: "metadata.png", Caption: caption, Series: series},
	}})
	var gotCaption, gotSeries string
	err := c.db.QueryRowContext(t.Context(), "SELECT caption, series FROM captures WHERE seq = ?", result.Seq).
		Scan(&gotCaption, &gotSeries)
	if err != nil || len(result.Warnings) != 2 || gotCaption != caption || gotSeries != series {
		t.Fatalf("legacy capture metadata was lost: warnings=%v err=%v", result.Warnings, err)
	}
	page, err := read(t.Context(), c, readInput{Seq: &result.Seq})
	if err != nil || len(page.Messages) != 1 || !page.Messages[0].Truncated || page.Messages[0].Text != body {
		t.Fatalf(
			"metadata-only truncation did not preserve the message body: messages=%d err=%v",
			len(page.Messages),
			err,
		)
	}
}

func testCaptureSeriesDefault(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t)
	c.workspaceRoot = t.TempDir()
	writeCapturePNG(t, filepath.Join(c.workspaceRoot, "series.png"), 24, 24)
	newCaptureTestHost(t, &c, host)
	// The two-byte rune starts at byte 63, so the limit falls inside it.
	prefix := strings.Repeat("a", maxSeriesBytes-1)
	result := requirePost(t, c, postInput{Text: "Three passes", RequestID: "series-default", Captures: []captureInput{
		{Path: "series.png", Caption: "First pass"},
		{Path: "series.png", Caption: "Second pass", Series: "audit"},
		{Path: "series.png", Caption: prefix + "é and more"},
	}})
	page, err := read(t.Context(), c, readInput{Seq: &result.Seq})
	if err != nil || len(page.Messages) != 1 || len(page.Messages[0].Captures) != 3 {
		t.Fatalf("capture message = %+v, %v", page, err)
	}
	var got []string
	for _, item := range page.Messages[0].Captures {
		got = append(got, item.Series)
	}
	if want := []string{"First pass", "audit", prefix}; !slices.Equal(got, want) {
		t.Fatalf("capture series = %q, want %q", got, want)
	}
}

func testCaptureUpgradeCompatibility(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t)
	c.workspaceRoot = t.TempDir()
	writeCapturePNG(t, filepath.Join(c.workspaceRoot, "keep.png"), 32, 32)
	assets := newCaptureTestHost(t, &c, host)
	input := postInput{Text: "Images", RequestID: "legacy-captures", Captures: make([]captureInput, maxCaptures+1)}
	for i := range input.Captures {
		input.Captures[i] = captureInput{Path: "keep.png"}
	}
	got := requirePost(t, c, input)
	if len(got.Warnings) != 1 || number(t, c.db, "SELECT COUNT(*) FROM captures") != maxCaptures+1 {
		t.Fatalf("legacy captures = %+v", got)
	}
	keep := assets.lastAsset
	temporary := filepath.Join(c.db.dir, "crashed.png")
	writeCapturePNG(t, temporary, 60, 40)
	orphan, _, err := assets.scope.Register(temporary, "")
	if err != nil {
		t.Fatal(err)
	}
	const stageID = "22d7717d-c037-431e-8cde-35a996dc3767"
	captureStage := filepath.Join(c.db.dir, "captures", ".capture-"+stageID)
	if err := os.MkdirAll(captureStage, 0o700); err != nil {
		t.Fatal(err)
	}
	assetStage := filepath.Join(c.db.dir, "assets", ".asset-"+stageID)
	unrelated := filepath.Join(c.db.dir, "assets", ".asset-other")
	for _, path := range []string{assetStage, unrelated} {
		if err := os.WriteFile(path, []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := sweepAbandonedCaptureFiles(t.Context(), c.db); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{assetStage, captureStage} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("owned staging path remained: %v", err)
		}
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("unowned path was removed: %v", err)
	}
	if _, _, err := assets.scope.Read(orphan); !errors.Is(err, extensionassets.ErrNotFound) {
		t.Fatalf("crashed capture was retained: %v", err)
	}
	if _, _, err := assets.scope.Read(keep); err != nil {
		t.Fatalf("referenced capture was removed: %v", err)
	}
}

func rejectedCaptureFixture(t *testing.T, c call, id, reason string) string {
	t.Helper()
	path := filepath.Join(c.workspaceRoot, "capture.png")
	switch reason {
	case "outside_root":
		foreign := filepath.Join(t.TempDir(), "foreign.png")
		writeCapturePNG(t, foreign, 2, 2)
		if err := os.Symlink(foreign, path); err != nil {
			t.Fatal(err)
		}
	case "not_image":
		if err := os.WriteFile(path, []byte("not the claimed image"), 0o600); err != nil {
			t.Fatal(err)
		}
	case "too_large":
		if err := os.WriteFile(path, make([]byte, extensionassets.MaxImageBytes+1), 0o600); err != nil {
			t.Fatal(err)
		}
	case "storage_full":
		writeCapturePNG(t, path, 2, 2)
		applySQL(t, c.db, `INSERT INTO captures
			(id, swarm_id, seq, author_name, series, caption, content_type, bytes, width, height, asset_id, thumb_asset_id)
			VALUES ('seed', ?, 1, 'lead', '', '', 'image/png', ?, 1, 1, 'full', 'thumb')`, id, captureCapacity)
	}
	return path
}

func testCaptureFromWorkingCopy(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	c = memberCall(c, "api")
	c.workspaceRoot = t.TempDir()
	worktree := t.TempDir()
	applySQL(t, c.db, "UPDATE members SET worktree_path = ? WHERE swarm_id = ? AND name = 'api'", worktree, id)
	path := filepath.Join(worktree, "capture")
	original := writeCapturePNG(t, path, 960, 400)
	assetHost := newCaptureTestHost(t, &c, host)
	input := doneInput{
		Summary: "Added an audit view", RequestID: "capture",
		Captures: []captureInput{{Path: "capture", Series: "audit", Caption: "First pass"}},
	}
	result, err := done(t.Context(), c, input)
	if err != nil {
		t.Fatal(err)
	}
	unchanged, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, unchanged) {
		t.Fatalf("working copy source changed: %v", err)
	}
	if err := os.RemoveAll(worktree); err != nil {
		t.Fatal(err)
	}
	replayed, err := done(t.Context(), c, input)
	if err != nil || replayed.Seq != result.Seq || assetHost.registrations != 1 {
		t.Fatalf("replay = %+v, %v, registrations = %d", replayed, err, assetHost.registrations)
	}
	assertStoredCapture(t, c, &assetHost.scope, result.Seq, original)
}

func assertStoredCapture(t *testing.T, c call, scope *extensionassets.Scope, seq int, original []byte) {
	t.Helper()
	page, err := read(t.Context(), c, readInput{Seq: new(seq)})
	if err != nil || len(page.Messages) != 1 || len(page.Messages[0].Captures) != 1 {
		t.Fatalf("capture message = %+v, %v", page, err)
	}
	item := page.Messages[0].Captures[0]
	if item.Series != "audit" || item.Caption != "First pass" || item.Width != 960 || item.Height != 400 {
		t.Fatalf("capture metadata = %+v", item)
	}
	var full, thumb string
	err = c.db.QueryRowContext(t.Context(), "SELECT asset_id, thumb_asset_id FROM captures WHERE id = ?", item.ID).
		Scan(&full, &thumb)
	if err != nil {
		t.Fatal(err)
	}
	imageData, media, err := scope.Read(full)
	if err != nil || media != "image/png" || !bytes.Equal(imageData, original) {
		t.Fatalf("stored capture is not the original PNG: %v, %q", err, media)
	}
	thumbnail, _, err := scope.Read(thumb)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(thumbnail))
	if err != nil || cfg.Width != 480 || cfg.Height != 200 {
		t.Fatalf("thumbnail = %+v, %v", cfg, err)
	}
}

func newCaptureTestHost(t *testing.T, c *call, host *testHost) *captureTestHost {
	t.Helper()
	scope := extensionassets.Scope{
		Home: config.HomePaths{ExtensionDataRoot: t.TempDir()}, Extension: Name,
		Workspace: c.workspace, Profile: store.DefaultProfileID,
	}
	dir, err := scope.Home.ExtensionDataPath(scope.Extension, scope.Workspace, scope.Profile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c.db.dir = dir
	assetHost := &captureTestHost{testHost: host, scope: scope}
	c.host = assetHost
	return assetHost
}

func testCaptureRegistrationFailure(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api")
	c = memberCall(c, "api")
	c.workspaceRoot = t.TempDir()
	writeCapturePNG(t, filepath.Join(c.workspaceRoot, "first.png"), 40, 30)
	writeCapturePNG(t, filepath.Join(c.workspaceRoot, "second.png"), 80, 60)
	assets := newCaptureTestHost(t, &c, host)
	before := number(t, c.db, "SELECT COUNT(*) FROM messages")
	input := postInput{
		Text: "Evidence", RequestID: "partial", Captures: []captureInput{{Path: "first.png"}, {Path: "second.png"}},
	}
	assets.failAt = 2
	if _, err := post(t.Context(), c, input); !errors.Is(err, errInterrupted) {
		t.Fatalf("post failure = %v, want interrupted registration", err)
	}
	if assets.lastAsset == "" {
		t.Fatal("the first image was not registered")
	}
	if _, _, err := assets.scope.Read(assets.lastAsset); !errors.Is(err, extensionassets.ErrNotFound) {
		t.Fatalf("orphan capture still readable: %v", err)
	}
	if got := number(t, c.db, "SELECT COUNT(*) FROM messages"); got != before {
		t.Fatalf("partial message stored, count = %d, want %d", got, before)
	}
	requirePost(t, c, input)
}

func testAnimatedWebPCapture(t *testing.T) {
	t.Parallel()
	const animated = "UklGRrwAAABXRUJQVlA4WAoAAAACAAAAAQAAAQAAQU5JTQYAAAD/////AABBTk1GRAAAAAAAAAAAAAEAAAEAAGQAAABW" +
		"UDhMLAAAAC8BQAAAH0CQbRvadtMTZNuGtp30BNm2oW1H/fzH/9tssw3IBihThVlE/2MHQU5NRkQAAAAAAAAAAAABAAABAABkAAAAVlA4TCwA" +
		"AAAvAUAAAB9AkG0b2nbTE2Tbhrad9ATZtqFtR/38x//bbLMNyAYoU4VZRP9jBw=="
	data, err := base64.StdEncoding.DecodeString(animated)
	if err != nil {
		t.Fatal(err)
	}
	thumb, width, height, err := captureThumbnail(data)
	if err != nil || width != 2 || height != 2 {
		t.Fatalf("animated input = %d×%d, %v", width, height, err)
	}
	img, err := png.Decode(bytes.NewReader(thumb))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, a := img.At(0, 0).RGBA()
	if r != 0x6161 || g != 0x6262 || b != 0x6363 || a != 0xffff {
		t.Fatalf("unexpected first frame pixel %#x %#x %#x %#x", r, g, b, a)
	}
}

type captureTestHost struct {
	*testHost
	scope          extensionassets.Scope
	registrations  int
	failAt         int
	lastAsset      string
	beforeRegister func(context.Context) error
}

func (h *captureTestHost) Request(ctx context.Context, method sdk.HostAPIMethod, params, result any) error {
	if method != sdk.HostAPIMethodAssetsRegister {
		return h.testHost.Request(ctx, method, params, result)
	}
	p, ok := params.(contracts.AssetsRegisterParams)
	r, typedResult := result.(*contracts.AssetsRegisterResult)
	if !ok || !typedResult || p.WorkspaceID != h.scope.Workspace {
		return errors.New("invalid asset registration")
	}
	h.registrations++
	if h.beforeRegister != nil {
		if err := h.beforeRegister(ctx); err != nil {
			return fmt.Errorf("wait for fixture capture registration: %w", err)
		}
	}
	if h.registrations == h.failAt {
		return errInterrupted
	}
	var err error
	r.Asset, r.ThumbAsset, err = h.scope.Register(p.Path, p.ThumbPath)
	h.lastAsset = r.Asset
	return err
}

func writeCapturePNG(t *testing.T, path string, width, height int) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewNRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, encoded.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}
