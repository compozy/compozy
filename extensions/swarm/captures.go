package swarm

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // register the GIF decoder
	_ "image/jpeg" // register the JPEG decoder
	"image/png"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"uuid"

	"github.com/compozy/compozy/internal/extensionassets"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"golang.org/x/image/draw"
)

const (
	captureCapacity    = 1 << 30
	captureNotImage    = "not_image"
	captureNotFound    = "not_found"
	captureOutsideRoot = "outside_root"
	maxCaptures        = 8
	maxCaptionBytes    = 500
	maxSeriesBytes     = 64
	thumbnailEdge      = 480
	maxDecodePixels    = 40_000_000
)

var captureSchema = `{"type":"array","description":"Optional image captures attached to this message. More than eight will be rejected from v0.9.0. ` +
	`Swarm copies each image and builds a thumbnail so later working copy removal keeps them.",` +
	`"items":{"type":"object","additionalProperties":false,"required":["path","caption"],` +
	`"properties":{` +
	`"path":{"type":"string","description":"File path to a PNG, JPEG, WebP, or GIF image ` +
	`(up to 10 MiB). A member in an own working copy may pass paths in that working copy or ` +
	`the workspace root. The lead and operator must pass paths in the workspace root, or ` +
	`Swarm rejects them with outside_root."},` +
	`"caption":{"type":"string","description":"Short caption shown with the image in the Swarm panel. Captions longer than 500 bytes will be rejected from v0.9.0."},` +
	`"series":{"type":"string","description":"Groups captures of the same screen in the Swarm panel. Defaults to the caption, cut to at most 64 bytes. Names longer than 64 bytes will be rejected from v0.9.0."}}}}`

type captureInput struct {
	Path    string `json:"path"`
	Caption string `json:"caption"`
	Series  string `json:"series"`
}

type capture struct {
	ID      string `json:"id"`
	Series  string `json:"series"`
	Caption string `json:"caption"`
	Bytes   int64  `json:"bytes"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

type stagedCapture struct {
	capture
	media             string
	path, thumbnail   string
	thumbnailBytes    int64
	asset, thumbAsset string
}

func captureRejected(reason string, limit int) error {
	data := details{fieldReason: reason}
	if limit != 0 {
		data[fieldLimit] = limit
	}
	message := "Capture rejected: " + reason + "."
	switch reason {
	case captureNotFound, captureOutsideRoot:
		message += " Copy the image into your working copy or the workspace, then pass that path."
	}
	return failure("capture_rejected", message, data)
}

func prepareCaptures(
	ctx context.Context, c call, a actor, draft messageDraft,
) (staged []stagedCapture, release func(committed bool), err error) {
	if len(draft.captures) == 0 {
		return nil, nil, nil
	}
	// The scope shares content-addressed assets across posts. Serialize publication,
	// rollback, and retention without holding the SQLite connection or the lifecycle gate.
	unlock, err := c.db.assets.lock(ctx, "captures")
	if err != nil {
		return nil, nil, fmt.Errorf("lock Swarm capture publication: %w", err)
	}
	ownedByRelease := false
	defer func() {
		if !ownedByRelease {
			unlock()
		}
	}()
	if _, found, err := lookupPost(ctx, c.db, a.swarmID, draft); err != nil || found {
		return nil, nil, err
	}
	if err := requireMutableSwarm(ctx, c.db, a.swarmID); err != nil {
		return nil, nil, err
	}
	if c.db.readOnly {
		return nil, nil, invalidState("read_only")
	}
	roots, err := captureRoots(ctx, c.db, c.workspaceRoot, a)
	if err != nil {
		return nil, nil, err
	}
	var used int64
	if err := c.db.QueryRowContext(ctx,
		"SELECT COALESCE(SUM(bytes + thumb_bytes), 0) FROM captures WHERE swarm_id = ?", a.swarmID,
	).Scan(&used); err != nil {
		return nil, nil, err
	}
	root, err := os.OpenRoot(c.db.dir)
	if err != nil {
		return nil, nil, err
	}
	registered := make(map[string]struct{}, 2*len(draft.captures))
	ownedByRelease = true
	release = func(committed bool) {
		defer unlock()
		var cleanupErr error
		if !committed {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.db.limits().captureRollbackTimeout)
			cleanupErr = discardCaptureAssets(cleanup, c.db, root, registered)
			cancel()
		}
		if err := errors.Join(cleanupErr, root.Close()); err != nil {
			slog.WarnContext(ctx, "Could not release Swarm capture resources", "swarm_id", a.swarmID, "error", err)
		}
	}
	defer func() {
		if err != nil {
			release(false)
			release = nil
		}
	}()
	staged, err = stageAndRegisterCaptures(ctx, c, root, roots, draft.captures, used, registered)
	return staged, release, err
}

func stageAndRegisterCaptures(
	ctx context.Context, c call, root *os.Root, roots []string, inputs []captureInput,
	used int64, registered map[string]struct{},
) (staged []stagedCapture, err error) {
	staging := filepath.Join("captures", ".capture-"+uuid.NewV4().String())
	if err := root.MkdirAll(staging, 0o700); err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, root.RemoveAll(staging)) }()
	staged = make([]stagedCapture, 0, len(inputs))
	for _, input := range inputs {
		item, err := stageCapture(ctx, root, staging, roots, input, captureCapacity-used)
		if err != nil {
			return nil, err
		}
		used += item.Bytes + item.thumbnailBytes
		staged = append(staged, item)
	}
	return staged, registerCaptures(ctx, c, staged, registered)
}

func captureRoots(ctx context.Context, q rowQuery, workspaceRoot string, a actor) ([]string, error) {
	if a.role == roleOperator {
		return []string{workspaceRoot}, nil
	}
	var worktree string
	err := q.QueryRowContext(ctx, `SELECT COALESCE(worktree_path, '') FROM members
		WHERE swarm_id = ? AND name = ?`, a.swarmID, a.name).Scan(&worktree)
	return []string{worktree, workspaceRoot}, err
}

func registerCaptures(ctx context.Context, c call, staged []stagedCapture, registered map[string]struct{}) error {
	for i := range staged {
		item := &staged[i]
		var result contracts.AssetsRegisterResult
		err := c.host.Request(ctx, sdk.HostAPIMethodAssetsRegister, contracts.AssetsRegisterParams{
			WorkspaceID: c.workspace, Path: item.path, ThumbPath: item.thumbnail,
		}, &result)
		for _, id := range []string{result.Asset, result.ThumbAsset} {
			if id != "" {
				registered[id] = struct{}{}
			}
		}
		if err != nil {
			return fmt.Errorf("register capture %s and its thumbnail: %w", item.ID, err)
		}
		if result.Asset == "" || result.ThumbAsset == "" {
			return errors.New("host did not register both capture assets")
		}
		item.asset, item.thumbAsset = result.Asset, result.ThumbAsset
	}
	return nil
}

func storeCaptures(ctx context.Context, tx *sql.Tx, a actor, seq int, staged []stagedCapture) error {
	for _, item := range staged {
		_, err := tx.ExecContext(ctx, `INSERT INTO captures
			(id, swarm_id, seq, author_name, series, caption, content_type, bytes, width, height,
			 asset_id, thumb_asset_id, thumb_bytes) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			item.ID, a.swarmID, seq, a.name, item.Series, item.Caption, item.media,
			item.Bytes, item.Width, item.Height, item.asset, item.thumbAsset, item.thumbnailBytes)
		if err != nil {
			return fmt.Errorf("persist capture %s: %w", item.ID, err)
		}
	}
	return nil
}

func discardCaptureAssets(
	ctx context.Context, q rowQuery, root *os.Root, registered map[string]struct{},
) error {
	unused := make([]string, 0, len(registered))
	for id := range registered {
		var used bool
		err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM captures WHERE asset_id = ? OR thumb_asset_id = ?)`,
			id, id).Scan(&used)
		if err != nil {
			return err
		}
		if !used {
			unused = append(unused, id)
		}
	}
	return extensionassets.RemoveRegistered(root, unused)
}

func stageCapture(
	ctx context.Context, root *os.Root, staging string, roots []string, input captureInput, remaining int64,
) (stagedCapture, error) {
	if err := ctx.Err(); err != nil {
		return stagedCapture{}, err
	}
	data, media, err := readCapture(roots, input.Path)
	if err != nil {
		return stagedCapture{}, err
	}
	size := int64(len(data))
	if size > remaining {
		return stagedCapture{}, captureRejected("storage_full", captureCapacity)
	}
	thumb, width, height, err := captureThumbnail(data)
	if err != nil {
		return stagedCapture{}, err
	}
	if size+int64(len(thumb)) > remaining {
		return stagedCapture{}, captureRejected("storage_full", captureCapacity)
	}
	item := stagedCapture{
		ID: "cap_" + uuid.NewV4().String(), Caption: input.Caption,
		Series: firstNonempty(input.Series, feedExcerpt(input.Caption, maxSeriesBytes)),
		Bytes:  size, Width: width, Height: height,
		media: media, thumbnailBytes: int64(len(thumb)),
	}
	item.path = filepath.Join(staging, item.ID)
	item.thumbnail = item.path + "-thumb"
	if err := root.WriteFile(item.path, data, 0o600); err != nil {
		return stagedCapture{}, err
	}
	if err := root.WriteFile(item.thumbnail, thumb, 0o600); err != nil {
		return stagedCapture{}, err
	}
	return item, nil
}

func readCapture(roots []string, path string) ([]byte, string, error) {
	var missing bool
	for _, dir := range roots {
		if dir == "" {
			continue
		}
		data, media, err := readCaptureFrom(dir, path)
		switch {
		case err == nil:
			return data, media, nil
		case errors.Is(err, fs.ErrNotExist):
			missing = true
		case errors.Is(err, extensionassets.ErrOutsideScope):
			continue
		case errors.Is(err, extensionassets.ErrTooLarge):
			return nil, "", captureRejected("too_large", extensionassets.MaxImageBytes)
		default:
			return nil, "", captureRejected(captureNotImage, 0)
		}
	}
	if missing {
		return nil, "", captureRejected(captureNotFound, 0)
	}
	return nil, "", captureRejected(captureOutsideRoot, 0)
}

func readCaptureFrom(dir, path string) (data []byte, media string, err error) {
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, "", err
	}
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(dir, path)
		if err != nil || !filepath.IsLocal(rel) {
			rel, err = filepath.Rel(canonical, path)
			if err != nil {
				return nil, "", extensionassets.ErrOutsideScope
			}
		}
		path = rel
	}
	if !filepath.IsLocal(path) {
		return nil, "", extensionassets.ErrOutsideScope
	}
	target, err := filepath.EvalSymlinks(filepath.Join(canonical, path))
	if err != nil {
		return nil, "", err
	}
	rel, err := filepath.Rel(canonical, target)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, "", extensionassets.ErrOutsideScope
	}
	root, err := os.OpenRoot(canonical)
	if err != nil {
		return nil, "", err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return extensionassets.ReadImage(root, rel)
}

func captureThumbnail(data []byte) ([]byte, int, int, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxDecodePixels/cfg.Height {
		return nil, 0, 0, captureRejected(captureNotImage, 0)
	}
	img, err := decodeCaptureImage(data, cfg, format)
	if err != nil {
		return nil, 0, 0, captureRejected(captureNotImage, 0)
	}
	longest := max(cfg.Width, cfg.Height)
	edge := min(longest, thumbnailEdge)
	width, height := max(1, cfg.Width*edge/longest), max(1, cfg.Height*edge/longest)
	thumb := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), img, img.Bounds(), draw.Src, nil)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, thumb); err != nil {
		return nil, 0, 0, err
	}
	return encoded.Bytes(), cfg.Width, cfg.Height, nil
}
