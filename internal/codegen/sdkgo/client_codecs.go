package sdkgo

import "github.com/dave/jennifer/jen"

// Keep PromptOriginMeta typed while mirroring its pointer-only daemon marshaler.
// The SDK also needs the method on values marshaled outside a queue entry.
func renderClientCodecs(g *typeGenerator, origin ClientPromptOrigin) []*jen.Statement {
	name, ok := g.preferred[origin.Type]
	if !ok {
		return nil
	}
	method := jen.Comment("MarshalJSON omits session-only fields for extension and component input.").Line().
		Func().Params(jen.Id("m").Id(name)).Id("MarshalJSON").Params().Params(jen.Index().Byte(), jen.Error()).Block(
		renderOriginVariant(origin.ExtensionKind, false),
		renderOriginVariant(origin.ComponentKind, true),
		jen.Type().Id("sessionOrigin").Id(name),
		jen.Return(jen.Qual("encoding/json", "Marshal").Call(jen.Id("sessionOrigin").Call(jen.Id("m")))),
	)
	return []*jen.Statement{method}
}

func renderOriginVariant(kind string, includeTitle bool) *jen.Statement {
	const jsonTagKey = "json"
	fields := []jen.Code{
		jen.Id("Kind").String().Tag(map[string]string{jsonTagKey: "kind"}),
		jen.Id("Provenance").String().Tag(map[string]string{jsonTagKey: "provenance"}),
	}
	values := []jen.Code{jen.Id("m").Dot("Kind"), jen.Id("m").Dot("Provenance")}
	if includeTitle {
		fields = append(
			fields,
			jen.Id("TitleAtSend").String().Tag(map[string]string{jsonTagKey: "title_at_send,omitempty"}),
		)
		values = append(values, jen.Id("m").Dot("TitleAtSend"))
	}
	return jen.If(jen.Id("m").Dot("Kind").Op("==").Lit(kind)).Block(
		jen.Return(jen.Qual("encoding/json", "Marshal").Call(jen.Struct(fields...).Values(values...))),
	)
}
