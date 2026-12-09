package transcriptblock

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/sdk/go/transcript"
)

func node(kind NodeType, props string, children ...Node) Node {
	return Node{Type: kind, Props: json.RawMessage(props), Children: children}
}

func block(root Node) Block {
	return Block{Block: Version, Root: root}
}

func requireInvalid(t *testing.T, block Block, pointer, message string) {
	t.Helper()
	_, err := Validate(block, Options{})
	failure, ok := errors.AsType[*ValidationError](err)
	if !ok || failure.Code != InvalidCode || failure.Pointer != pointer || !strings.Contains(failure.Message, message) {
		t.Fatalf("Validate() error = %v, want %s at %s containing %q", err, InvalidCode, pointer, message)
	}
}

func requireValid(t *testing.T, block Block) Block {
	t.Helper()
	normalized, err := Validate(block, Options{})
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	return normalized
}

// The block boundary owns the closed vocabulary, resource limits, and safe normalized wire value.
func TestValidate(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a valid issue card intact [UT-001]", func(t *testing.T) {
		t.Parallel()
		card := block(node(
			NodeCard,
			`{"title":"Issue"}`,
			node(NodeBadge, `{"label":"Done","tone":"success"}`),
			node(NodeMetadata, `{"items":[{"label":"Assignee","value":"Pedro"}]}`),
			tableRows(3),
			node(NodeProgress, `{"value":0.5}`),
			node(
				NodeActions,
				`{"items":[{"id":"o","title":"Open","kind":"url","url":"https://a"},{"id":"c","title":"Copy","kind":"copy","content":"ENG-42"}]}`,
			),
		))
		if got := requireValid(t, card); !reflect.DeepEqual(got, card) {
			t.Fatalf("normalized = %#v, want %#v", got, card)
		}
		if actions := Actions(
			card,
		); len(actions) != 2 || actions["o"].URL != "https://a" ||
			actions["c"].Content != "ENG-42" {
			t.Fatalf("Actions() = %#v", actions)
		}
	})

	t.Run("Should reject a node outside the vocabulary [UT-002]", func(t *testing.T) {
		t.Parallel()
		requireInvalid(t, block(node("iframe", "{}")), "/root/type", "unknown")
	})

	t.Run("Should enforce the total node budget [UT-003]", func(t *testing.T) {
		t.Parallel()
		leaves := make([]Node, 500)
		for i := range leaves {
			leaves[i] = node(NodeText, `{"content":""}`)
		}
		requireValid(t, block(node(NodeCard, "{}", leaves[:499]...)))
		requireInvalid(t, block(node(NodeCard, "{}", leaves...)), "/root", "exceeds 500 nodes")
	})

	t.Run("Should enforce the depth budget [UT-004]", func(t *testing.T) {
		t.Parallel()
		tree := node(NodeText, `{"content":""}`)
		for range 7 {
			tree = node(NodeCard, "{}", tree)
		}
		requireValid(t, block(tree))
		requireInvalid(t, block(node(NodeCard, "{}", tree)), "/root", "depth 8")
	})

	t.Run("Should truncate markdown with a marker [UT-005]", func(t *testing.T) {
		t.Parallel()
		props := `{"content":"` + strings.Repeat("a", 65537) + `"}`
		normalized := requireValid(t, block(node(NodeMarkdown, props)))
		var got struct{ Content string }
		if err := json.Unmarshal(normalized.Root.Props, &got); err != nil {
			t.Fatalf("decode normalized props: %v", err)
		}
		if len(got.Content) != 65536 || !strings.HasSuffix(got.Content, truncationMarker) {
			t.Fatalf(
				"truncated markdown length = %d, marker present = %t",
				len(got.Content),
				strings.HasSuffix(got.Content, truncationMarker),
			)
		}
	})

	t.Run("Should truncate table rows and preserve the overflow count [UT-006]", func(t *testing.T) {
		t.Parallel()
		requireOverflow(t, tableRows(101), "rows", 100, 1)
	})

	t.Run("Should require HTTPS for image sources [UT-007]", func(t *testing.T) {
		t.Parallel()
		for _, url := range []string{"http://x/y.png", "data:image/png;base64,a"} {
			requireInvalid(t, block(node(NodeCard, "{}", node(NodeImage, `{"url":"`+url+`","alt":"Image"}`))),
				"/root/children/0/props/url", "must use https")
		}
		requireValid(t, block(node(NodeImage, `{"url":"https://x/y.png","alt":"Image"}`)))
	})

	t.Run("Should reject duplicate action IDs across the tree [UT-008]", func(t *testing.T) {
		t.Parallel()
		actions := node(NodeActions, `{"items":[{"id":"open","title":"Open","kind":"url","url":"https://a"}]}`)
		requireInvalid(
			t,
			block(node(NodeCard, "{}", actions, actions)),
			"/root/children/1/props/items/0/id",
			"duplicate action id",
		)
	})

	t.Run("Should permit handler actions only for live frames [UT-009]", func(t *testing.T) {
		t.Parallel()
		b := block(
			node(NodeActions, `{"items":[{"id":"retry","title":"Retry","kind":"handler","handler":"handler_1"}]}`),
		)
		requireInvalid(t, b, "/root/props/items/0/kind", "live frame")
		if _, err := Validate(b, Options{AllowHandlers: true}); err != nil {
			t.Fatalf("Validate(live) error = %v", err)
		}
	})

	t.Run("Should enforce the text limit in bytes [UT-010]", func(t *testing.T) {
		t.Parallel()
		requireValid(t, block(node(NodeText, `{"content":"`+strings.Repeat("é", 2048)+`"}`)))
		requireInvalid(
			t,
			block(node(NodeText, `{"content":"`+strings.Repeat("é", 2048)+`a"}`)),
			"/root/props/content",
			"exceeds 4 KiB",
		)
	})

	t.Run("Should reject a block one byte over the wire budget [UT-011]", func(t *testing.T) {
		t.Parallel()
		b := block(node(NodeCard, "{}"))
		b.Footer = "x"
		wire, err := json.Marshal(b)
		if err != nil {
			t.Fatalf("marshal baseline: %v", err)
		}
		b.Footer = strings.Repeat("x", (256<<10)-len(wire)+1)
		requireValid(t, b)
		b.Footer += "x"
		requireInvalid(t, b, "/root", "exceeds 256 KiB")
	})

	t.Run("Should validate the block serialized by the Go SDK [UT-037]", func(t *testing.T) {
		t.Parallel()
		b := transcript.NewBlock(
			transcript.Card(transcript.CardProps{Title: "Issue"}, transcript.Badge("Done", transcript.ToneSuccess)),
		)
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatalf("marshal SDK block: %v", err)
		}
		got, err := Decode(data, Options{})
		if err != nil || got.Block != Version || got.Root.Type != NodeCard {
			t.Fatalf("Decode() = %#v, %v; want a v1 card", got, err)
		}
	})
}

func tableRows(count int) Node {
	rows := strings.Repeat(`{"cells":{"status":"Open"}},`, count)
	return node(NodeTable, `{"columns":[{"key":"status","label":"Status"}],"rows":[`+strings.TrimSuffix(rows, ",")+`]}`)
}

func requireOverflow(t *testing.T, input Node, property string, length, overflow int) {
	t.Helper()
	normalized := requireValid(t, block(input))
	var props map[string]json.RawMessage
	if err := json.Unmarshal(normalized.Root.Props, &props); err != nil {
		t.Fatalf("decode normalized props: %v", err)
	}
	var got []json.RawMessage
	if err := json.Unmarshal(props[property], &got); err != nil || len(got) != length {
		t.Fatalf("%s has %d items, error = %v; want %d", property, len(got), err, length)
	}
	var count int
	if err := json.Unmarshal(props["overflow"], &count); err != nil || count != overflow {
		t.Fatalf("overflow = %d, error = %v; want %d", count, err, overflow)
	}
	if next := requireValid(t, normalized); !reflect.DeepEqual(next, normalized) {
		t.Fatalf("second validation changed normalized props: %s then %s", normalized.Root.Props, next.Root.Props)
	}
}

func TestValidateVisualization(t *testing.T) {
	t.Parallel()

	t.Run("Should enforce chart count and aligned series with nullable gaps [UT-056]", func(t *testing.T) {
		t.Parallel()
		series := `{"label":"Series","values":[null` + strings.Repeat(",1", 59) + `]}`
		labels := `"Day"` + strings.Repeat(`,"Day"`, 59)
		chart := func(labels, series string) Block {
			return block(node(NodeChart, `{"kind":"line","labels":[`+labels+`],"series":[`+series+`]}`))
		}
		requireValid(t, chart(labels, series+","+series+","+series))
		requireInvalid(t, chart(labels, series+","+series+","+series+","+series), "/root/props/series", "exceeds 3")
		requireInvalid(t, chart(labels+`,"Day"`, series), "/root/props/labels", "60")
		requireInvalid(t, chart(`"Day"`, series), "/root/props/series/0/values", "length must match")
		requireInvalid(t, chart(`"Day"`, `{"label":"Series","values":[1],"previous":[1,2]}`),
			"/root/props/series/0/previous", "length must match")
	})

	t.Run("Should validate formats, conditions, meter sums and table kinds [UT-057]", func(t *testing.T) {
		t.Parallel()
		requireInvalid(
			t,
			block(node(NodeStat, `{"label":"Spend","value":10,"format":"currency:usd"}`)),
			"/root/props/format",
			"invalid format",
		)
		requireInvalid(
			t,
			block(node(NodeStat, `{"label":"Spend","value":"10","goodWhen":"left"}`)),
			"/root/props/goodWhen",
			"expected one of",
		)
		requireInvalid(
			t,
			block(node(NodeProgress, `{"value":1,"segments":[{"label":"A","value":0.55},{"label":"B","value":0.55}]}`)),
			"/root/props/segments",
			"sum to at most 1",
		)
		requireInvalid(
			t,
			block(node(NodeTable, `{"columns":[{"key":"trend","label":"Trend","kind":"chart"}],"rows":[]}`)),
			"/root/props/columns/0/kind",
			"expected one of",
		)
		requireValid(t, block(node(NodeStat, `{"label":"Spend","value":10,"format":"currency:USD","goodWhen":"down"}`)))
		requireValid(
			t,
			block(
				node(
					NodeTable,
					`{"columns":[{"key":"trend","label":"Trend","kind":"sparkline"}],"rows":[{"cells":{"trend":[1`+
						strings.Repeat(",1", 59)+`]}}]}`,
				),
			),
		)
	})

	t.Run("Should validate media links and bounded interactive props [UT-058]", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, props, pointer string
			kind                 NodeType
		}{
			{"Should reject an insecure gallery image", `{"items":[{"title":"Issue","image":"http://a"}]}`, "/items/0/image", NodeGallery},
			{"Should reject an insecure list link", `{"items":[{"title":"Issue","href":"http://a"}]}`, "/items/0/href", NodeList},
			{"Should reject an insecure source URL", `{"items":[{"id":"1","title":"Issue","site":"Example","url":"http://a"}]}`, "/items/0/url", NodeSources},
			{"Should reject an insecure table link", `{"columns":[{"key":"pr","label":"PR","kind":"link"}],"rows":[{"cells":{"pr":{"text":"PR","url":"http://a"}}}]}`,
				"/rows/0/cells/pr/url", NodeTable},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				requireInvalid(t, block(node(tc.kind, tc.props)), "/root/props"+tc.pointer, "must use https")
			})
		}
		for _, count := range []int{1, 6} {
			options := strings.TrimSuffix(strings.Repeat(`{"id":"a","title":"A"},`, count), ",")
			requireInvalid(
				t,
				block(node(NodeChoice, `{"question":"Choose","options":[`+options+`]}`)),
				"/root/props/options",
				"2 to 5",
			)
		}
		variants := strings.TrimSuffix(strings.Repeat(`{"id":"a","label":"A","body":"Body"},`, 5), ",")
		requireInvalid(
			t,
			block(node(NodeDraft, `{"kind":"email","body":"Body","variants":[`+variants+`]}`)),
			"/root/props/variants",
			"0 to 4",
		)
		items := strings.TrimSuffix(strings.Repeat(`{"title":"Item"},`, 51), ",")
		requireOverflow(t, node(NodeList, `{"items":[`+items+`]}`), "items", 50, 1)
	})
}

// Previews, saved cards, and live frames leave the daemon, so they share one block redaction.
func TestRedactBlock(t *testing.T) {
	t.Parallel()

	const secret = "sk-preview-4f9c2a7e1b3d5f60"
	t.Cleanup(redact.RegisterRequiredSecret(secret))
	secrets := redact.RegisteredSecretSnapshot()

	t.Run("Should remove a bound secret and keep the block protocol", func(t *testing.T) {
		t.Parallel()
		card := block(node(
			NodeCard,
			`{"title":"Deploy `+secret+`"}`,
			node(NodeBadge, `{"label":"Ready","tone":"success"}`),
			node(NodeText, `{"content":"token `+secret+`"}`),
		))
		safe, changed, err := RedactBlock(card, secrets)
		if err != nil {
			t.Fatalf("RedactBlock() error = %v", err)
		}
		wire, err := json.Marshal(safe)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		if !changed || strings.Contains(string(wire), secret) {
			t.Fatalf("RedactBlock() = %s, changed %v, want the secret removed", wire, changed)
		}
		if safe.Block != Version || safe.Root.Type != NodeCard || safe.Root.Children[0].Type != NodeBadge ||
			!strings.Contains(string(safe.Root.Children[0].Props), `"tone":"success"`) {
			t.Fatalf("RedactBlock() = %s, want version, node types, and tone kept", wire)
		}
	})

	t.Run("Should return a block without secrets unchanged", func(t *testing.T) {
		t.Parallel()
		card := block(node(NodeCard, `{"title":"Issue"}`, node(NodeText, `{"content":"ENG-42"}`)))
		safe, changed, err := RedactBlock(card, secrets)
		if err != nil || changed || !reflect.DeepEqual(safe, card) {
			t.Fatalf("RedactBlock() = %#v, changed %v, error %v, want the input unchanged", safe, changed, err)
		}
	})
}
