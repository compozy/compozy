package protocol

type AssetsRegisterParams struct {
	WorkspaceID string `json:"workspace_id"`
	Path        string `json:"path"`
	ThumbPath   string `json:"thumb_path,omitempty"`
}

type AssetsRegisterResult struct {
	Asset      string `json:"asset"`
	ThumbAsset string `json:"thumb_asset,omitempty"`
}
