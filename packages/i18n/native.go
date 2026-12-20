package i18n

import "embed"

// Native contains the locale registry and server-rendered messages.
//
//go:embed src/locale-registry.json messages/native_*/*.json
var Native embed.FS
