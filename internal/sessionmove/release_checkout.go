package sessionmove

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/worktree"
)

func releasePreview(preview worktree.ReleasePreview) contract.ReleaseCheckoutPreview {
	result := contract.ReleaseCheckoutPreview{
		WorktreeID: preview.WorktreeID, Path: preview.Path, Bytes: preview.Bytes, BytesPartial: preview.BytesPartial,
		PreviewDigest: preview.PreviewDigest, DifferingCount: len(preview.DifferingFiles),
		DifferingFiles: make([]contract.ReleaseCheckoutDifference, 0, len(preview.DifferingFiles)),
		Ignored: contract.ReleaseCheckoutIgnored{
			Entries: make([]contract.ReleaseCheckoutIgnoredEntry, 0, len(preview.Ignored.Entries)),
			Count:   preview.Ignored.Count, Bytes: preview.Ignored.Bytes, BytesPartial: preview.Ignored.BytesPartial,
			RegenerablePresent: append([]string{}, preview.Ignored.RegenerablePresent...),
		},
	}
	for _, file := range preview.DifferingFiles {
		result.DifferingFiles = append(result.DifferingFiles, contract.ReleaseCheckoutDifference(file))
	}
	for _, entry := range preview.Ignored.Entries {
		result.Ignored.Entries = append(result.Ignored.Entries, contract.ReleaseCheckoutIgnoredEntry(entry))
	}
	return result
}

func (c *Coordinator) PreviewLocalCheckout(ctx context.Context, id string) (contract.ReleaseCheckoutPreview, error) {
	result, err := c.peer.Service.PreviewReleaseCheckout(ctx, id)
	return releasePreview(result), err
}

func (c *Coordinator) ReleaseLocalCheckout(
	ctx context.Context,
	id, digest string,
) (contract.ReleaseCheckoutResponse, error) {
	result, err := c.peer.Service.ReleaseCheckout(ctx, id, digest)
	if err != nil {
		return contract.ReleaseCheckoutResponse{}, err
	}
	files := make([]string, 0, len(result.DifferingFiles))
	for _, file := range result.DifferingFiles {
		files = append(files, file.Path)
	}
	return contract.ReleaseCheckoutResponse{Removed: true, Path: result.Path, DifferingFiles: files}, nil
}
