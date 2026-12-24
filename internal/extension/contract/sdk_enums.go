package contract

import (
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcriptblock"
)

// SDKEnumContract binds one daemon enum type to its closed public wire vocabulary.
type SDKEnumContract struct {
	Value  any
	Values []string
}

// SDKEnumContracts returns the enums whose Go SDK declarations require generated constants.
func SDKEnumContracts() []SDKEnumContract {
	return []SDKEnumContract{
		{Value: transcriptblock.NodeType(""), Values: transcriptblock.NodeTypeValues()},
		{Value: transcriptblock.ActionKind(""), Values: transcriptblock.ActionKindValues()},
		{Value: transcriptblock.Origin(""), Values: transcriptblock.OriginValues()},

		{Value: session.Disposition(""), Values: session.DispositionValues()},
		{Value: store.SteerDeliveryMode(""), Values: store.SteerDeliveryModeValues()},
		{Value: IssueSeverity(""), Values: IssueSeverityValues()},
		{Value: CommandFlagType(""), Values: CommandFlagTypeValues()},
		{Value: ModelSourceOptionKind(""), Values: ModelSourceOptionKindValues()},
		{Value: hooks.LoopGenerationOrigin(""), Values: hooks.LoopGenerationOriginValues()},
		{Value: hooks.InputMentionKind(""), Values: hooks.InputMentionKindValues()},
		{Value: extensionprotocol.PanelPresentation(""), Values: extensionprotocol.PanelPresentationValues()},
	}
}
