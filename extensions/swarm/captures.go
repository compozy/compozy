package swarm

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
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
	captureCapacity = 1 << 30
	captureNotImage = "not_image"
	thumbnailEdge   = 480
	maxDecodePixels = 40_000_000
	captureSchema   = `{"type":"array","description":"Optional image captures attached to this message. ` +
		`Swarm copies each image and builds a thumbnail so later working copy removal keeps them.",` +
		`"items":{"type":"object","additionalProperties":false,"required":["path","caption","series"],` +
		`"properties":{` +
		`"path":{"type":"string","description":"File path to a PNG, JPEG, WebP, or GIF image ` +
		`(up to 10 MiB). A member in an own working copy may pass paths in that working copy or ` +
		`the workspace root. The lead and operator must pass paths in the workspace root, or ` +
		`Swarm rejects them with outside_root."},` +
		`"caption":{"type":"string","description":"Short caption shown with the capture in the feed ` +
		`and Progress tab."},` +
		`"series":{"type":"string","description":"Series name that groups successive captures of the ` +
		`same screen in the Progress tab."}}}}`
)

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
	media           string
	path, thumbnail string
	thumbnailBytes  int64
}

func captureRejected(reason string, limit int) error {
	data := details{fieldReason: reason}
	if limit != 0 {
		data[fieldLimit] = limit
	}
	return failure("capture_rejected", "Capture rejected: "+reason+".", data)
}

func ingestCaptures(
	ctx context.Context, tx *sql.Tx, c call, a actor, seq int, inputs []captureInput,
) (err error) {
	if len(inputs) == 0 {
		return nil
	}
	roots, err := captureRoots(ctx, tx, c.workspaceRoot, a)
	if err != nil {
		return err
	}
	var used int64
	err = tx.QueryRowContext(ctx,
		"SELECT COALESCE(SUM(bytes + thumb_bytes), 0) FROM captures WHERE swarm_id = ?", a.swarmID,
	).Scan(&used)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(c.db.dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	staging := filepath.Join("captures", ".capture-"+uuid.NewV4().String())
	if err := root.MkdirAll(staging, 0o700); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.RemoveAll(staging)) }()
	staged := make([]stagedCapture, 0, len(inputs))
	for _, input := range inputs {
		item, err := stageCapture(ctx, root, staging, roots, input, captureCapacity-used)
		if err != nil {
			return err
		}
		used += item.Bytes + item.thumbnailBytes
		staged = append(staged, item)
	}
	registered, err := registerCaptures(ctx, tx, c, a, seq, staged)
	if err != nil && len(registered) > 0 {
		if cleanupErr := discardCaptureAssets(ctx, tx, root, a.swarmID, seq, registered); cleanupErr != nil {
			slog.WarnContext(ctx, "Could not discard unreferenced capture assets", "swarm_id", a.swarmID)
		}
	}
	return err
}

func captureRoots(ctx context.Context, tx *sql.Tx, workspaceRoot string, a actor) ([]string, error) {
	if a.role == roleOperator {
		return []string{workspaceRoot}, nil
	}
	var worktree string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(worktree_path, '') FROM members
		WHERE swarm_id = ? AND name = ?`, a.swarmID, a.name).Scan(&worktree)
	return []string{worktree, workspaceRoot}, err
}

func registerCaptures(
	ctx context.Context, tx *sql.Tx, c call, a actor, seq int, staged []stagedCapture,
) (map[string]struct{}, error) {
	registered := make(map[string]struct{}, 2*len(staged))
	for _, item := range staged {
		var result contracts.AssetsRegisterResult
		err := c.host.Request(ctx, sdk.HostAPIMethodAssetsRegister, contracts.AssetsRegisterParams{
			WorkspaceID: c.workspace, Path: item.path, ThumbPath: item.thumbnail,
		}, &result)
		if err != nil {
			return registered, err
		}
		if result.Asset == "" || result.ThumbAsset == "" {
			return registered, errors.New("host did not register both capture assets")
		}
		registered[result.Asset], registered[result.ThumbAsset] = struct{}{}, struct{}{}
		_, err = tx.ExecContext(ctx, `INSERT INTO captures
			(id, swarm_id, seq, author_name, series, caption, content_type, bytes, width, height,
			 asset_id, thumb_asset_id, thumb_bytes) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			item.ID, a.swarmID, seq, a.name, item.Series, item.Caption, item.media,
			item.Bytes, item.Width, item.Height, result.Asset, result.ThumbAsset, item.thumbnailBytes)
		if err != nil {
			return registered, err
		}
	}
	return registered, nil
}

func discardCaptureAssets(
	ctx context.Context, tx *sql.Tx, root *os.Root, swarmID string, seq int, registered map[string]struct{},
) error {
	unused := make([]string, 0, len(registered))
	for id := range registered {
		var used bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM captures
			WHERE (swarm_id <> ? OR seq <> ?) AND (asset_id = ? OR thumb_asset_id = ?))`,
			swarmID, seq, id, id).Scan(&used)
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
		ID: "cap_" + uuid.NewV4().String(), Series: input.Series, Caption: input.Caption,
		Bytes: size, Width: width, Height: height,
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
		return nil, "", captureRejected("not_found", 0)
	}
	return nil, "", captureRejected("outside_root", 0)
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
