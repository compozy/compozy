// Package schema embeds the search schema and its independent migration history.
package schema

import "embed"

//go:embed schema.sql migrations/*.sql migrations/atlas.sum
var Files embed.FS
