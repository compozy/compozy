package overview

import (
	"bytes"
	"html"
	"html/template"
	"strings"
	"sync"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Authored text is Markdown. Raw HTML is shown as text, images become their alternative text and
// links keep only safe targets, so authored text can never add markup, scripts, styles or loads.
var (
	proseMarkdown = sync.OnceValue(func() goldmark.Markdown {
		return goldmark.New(
			goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(safeLinks{}, 100))),
			goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(literalHTML{}, 100))),
		)
	})
	inlineMarkdown = sync.OnceValue(func() goldmark.Markdown {
		return goldmark.New(
			goldmark.WithParser(parser.NewParser(
				parser.WithBlockParsers(util.Prioritized(parser.NewParagraphParser(), 1000)),
				parser.WithInlineParsers(parser.DefaultInlineParsers()...),
				parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
				parser.WithASTTransformers(util.Prioritized(safeLinks{}, 100)),
			)),
			goldmark.WithRendererOptions(renderer.WithNodeRenderers(
				util.Prioritized(literalHTML{}, 100),
				util.Prioritized(bareParagraphs{}, 100),
			)),
		)
	})
)

// prose renders block Markdown.
func prose(source string) template.HTML {
	return convert(proseMarkdown(), source)
}

// inline renders Markdown that stays inside one element. Block syntax is shown as text.
func inline(source string) template.HTML {
	return convert(inlineMarkdown(), strings.TrimSpace(source))
}

func convert(md goldmark.Markdown, source string) template.HTML {
	if source == "" {
		return ""
	}
	var out bytes.Buffer
	if err := md.Convert([]byte(source), &out); err != nil {
		return template.HTML(html.EscapeString(source)) //nolint:gosec // Escaped text.
	}
	//nolint:gosec // goldmark output without raw HTML and with filtered link targets.
	return template.HTML(strings.TrimSpace(out.String()))
}

// safeTarget accepts in-page anchors, relative paths and web or mail links.
func safeTarget(target string) bool {
	target = strings.TrimSpace(target)
	if target == "" || strings.HasPrefix(target, "//") || strings.ContainsAny(target, "\\\x00") {
		return false
	}
	lower := strings.ToLower(target)
	for _, scheme := range []string{"https://", "http://", "mailto:"} {
		if strings.HasPrefix(lower, scheme) {
			return true
		}
	}
	end := strings.IndexAny(target, "/?#")
	if end < 0 {
		end = len(target)
	}
	return !strings.Contains(target[:end], ":")
}

// safeLinks unwraps links with unsafe targets and replaces every image with its text.
type safeLinks struct{}

func (safeLinks) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	var unwrap []ast.Node
	var autolinks []*ast.AutoLink
	eachDescendant(doc, func(node ast.Node) {
		switch n := node.(type) {
		case *ast.Image:
			unwrap = append(unwrap, n)
		case *ast.Link:
			if !safeTarget(string(n.Destination)) {
				unwrap = append(unwrap, n)
			}
		case *ast.AutoLink:
			if !safeTarget(string(n.URL(reader.Source()))) {
				autolinks = append(autolinks, n)
			}
		}
	})
	for _, node := range unwrap {
		parent := node.Parent()
		for child := node.FirstChild(); child != nil; {
			next := child.NextSibling()
			parent.InsertBefore(parent, node, child)
			child = next
		}
		parent.RemoveChild(parent, node)
	}
	for _, link := range autolinks {
		parent := link.Parent()
		parent.ReplaceChild(parent, link, ast.NewString(link.Label(reader.Source())))
	}
}

// eachDescendant calls visit for every node below node, parents before children. Unlike ast.Walk,
// it has no error to drop.
func eachDescendant(node ast.Node, visit func(ast.Node)) {
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		visit(child)
		eachDescendant(child, visit)
	}
}

// writeAll writes each part in order and returns the first write error.
func writeAll(w util.BufWriter, parts ...string) error {
	for _, part := range parts {
		if _, err := w.WriteString(part); err != nil {
			return err
		}
	}
	return nil
}

// literalHTML shows raw HTML as escaped text.
type literalHTML struct{}

func (literalHTML) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(
		ast.KindRawHTML,
		func(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
			if raw, ok := node.(*ast.RawHTML); ok && entering {
				for i := range raw.Segments.Len() {
					segment := raw.Segments.At(i)
					if err := writeAll(w, html.EscapeString(string(segment.Value(source)))); err != nil {
						return ast.WalkStop, err
					}
				}
			}
			return ast.WalkSkipChildren, nil
		},
	)
	reg.Register(
		ast.KindHTMLBlock,
		func(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
			block, ok := node.(*ast.HTMLBlock)
			if !ok {
				return ast.WalkContinue, nil
			}
			if !entering {
				closure := ""
				if block.HasClosure() {
					closure = html.EscapeString(string(block.ClosureLine.Value(source)))
				}
				if err := writeAll(w, closure, "</p>\n"); err != nil {
					return ast.WalkStop, err
				}
				return ast.WalkContinue, nil
			}
			if err := writeAll(w, "<p>"); err != nil {
				return ast.WalkStop, err
			}
			lines := block.Lines()
			for i := range lines.Len() {
				line := lines.At(i)
				if err := writeAll(w, html.EscapeString(string(line.Value(source)))); err != nil {
					return ast.WalkStop, err
				}
			}
			return ast.WalkContinue, nil
		},
	)
}

// bareParagraphs renders paragraphs without an element. A space joins consecutive paragraphs.
type bareParagraphs struct{}

func (bareParagraphs) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(
		ast.KindParagraph,
		func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
			if !entering && node.NextSibling() != nil {
				if err := writeAll(w, " "); err != nil {
					return ast.WalkStop, err
				}
			}
			return ast.WalkContinue, nil
		},
	)
}
