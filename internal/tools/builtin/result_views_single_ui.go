package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

// singleResultUI keeps the surface publisher and catalog reader on the minimal
// result contract: a tiny acknowledgement and the compact catalog respectively.
var singleResultUI = map[toolspkg.ToolID]SingleResultReason{
	toolspkg.ToolIDUI:        SingleResultMinimal,
	toolspkg.ToolIDUICatalog: SingleResultContent,
}
