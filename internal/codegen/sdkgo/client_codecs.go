package sdkgo

import (
	"reflect"

	"github.com/dave/jennifer/jen"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
)

// Keep PromptOriginMeta typed while mirroring its pointer-only daemon marshaler.
// The SDK also needs the method on values marshaled outside a queue entry.
func renderClientCodecs(g *typeGenerator) []*jen.Statement {
	name, ok := g.preferred[reflect.TypeFor[contract.PromptOriginMeta]()]
	if !ok {
		return nil
	}
	method := jen.Comment("MarshalJSON omits session-only fields for extension and component input.").Line().
		Func().Params(jen.Id("m").Id(name)).Id("MarshalJSON").Params().Params(jen.Index().Byte(), jen.Error()).Block(
		renderOriginVariant(acp.PromptOriginKindExtension),
		renderOriginVariant(acp.PromptOriginKindComponent),
		jen.Type().Id("sessionOrigin").Id(name),
		jen.Return(jen.Qual("encoding/json", "Marshal").Call(jen.Id("sessionOrigin").Call(jen.Id("m")))),
	)
	return []*jen.Statement{method}
}

func renderOriginVariant(kind string) *jen.Statement {
	fields := []jen.Code{
		jen.Id("Kind").String().Tag(map[string]string{"json": "kind"}),
		jen.Id("Provenance").String().Tag(map[string]string{"json": "provenance"}),
	}
	values := []jen.Code{jen.Id("m").Dot("Kind"), jen.Id("m").Dot("Provenance")}
	if kind == acp.PromptOriginKindComponent {
		fields = append(
			fields,
			jen.Id("TitleAtSend").String().Tag(map[string]string{"json": "title_at_send,omitempty"}),
		)
		values = append(values, jen.Id("m").Dot("TitleAtSend"))
	}
	return jen.If(jen.Id("m").Dot("Kind").Op("==").Lit(kind)).Block(
		jen.Return(jen.Qual("encoding/json", "Marshal").Call(jen.Struct(fields...).Values(values...))),
	)
}
