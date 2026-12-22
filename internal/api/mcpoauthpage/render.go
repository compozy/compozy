// Package mcpoauthpage renders the page a browser lands on after an MCP OAuth redirect reaches the
// daemon's loopback callback. The page is standalone: its styles, fonts and brand images are
// embedded and inlined as data URIs, so it needs no other route and runs under a CSP that only
// admits its own hashed style and script.
package mcpoauthpage

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"io"
	"strings"
	"sync"
)

//go:embed page.html.tmpl page.css page.js assets/*
var files embed.FS

// pageAssets holds the stylesheet (self-hosted faces, generated theme tokens, layout), script,
// images and the CSP with the style and script hashes.
type pageAssets struct {
	template *template.Template
	css      string
	script   string
	symbol   string
	converge string
	horizon  string
	policy   string
}

// The assets are fixed for the process. The first callback builds them, so other commands do not
// keep about 2 MB that they never read.
var loadAssets = sync.OnceValue(func() *pageAssets {
	css := buildCSS()
	script := mustRead("page.js")
	return &pageAssets{
		template: template.Must(template.ParseFS(files, "page.html.tmpl")),
		css:      css,
		script:   script,
		symbol:   dataURI("image/png", "assets/symbol.png"),
		converge: dataURI("image/jpeg", "assets/converge.jpg"),
		horizon:  dataURI("image/jpeg", "assets/horizon.jpg"),
		policy:   contentSecurityPolicy(css, script),
	}
})

var fontFaces = []struct {
	family string
	file   string
}{
	{family: "Figtree Variable", file: "assets/figtree.woff2"},
	{family: "Instrument Sans Variable", file: "assets/instrument-sans.woff2"},
	{family: "Geist Mono Variable", file: "assets/geist-mono.woff2"},
}

// ContentSecurityPolicy is the policy every rendered page must be served with.
func ContentSecurityPolicy() string {
	return loadAssets().policy
}

// Render writes the callback page for one outcome.
func Render(w io.Writer, page Page) error {
	var buf bytes.Buffer
	assets := loadAssets()
	if err := assets.template.Execute(&buf, newView(page, assets)); err != nil {
		return fmt.Errorf("mcpoauthpage: render: %w", err)
	}
	if _, err := buf.WriteTo(w); err != nil {
		return fmt.Errorf("mcpoauthpage: write: %w", err)
	}
	return nil
}

func buildCSS() string {
	var css strings.Builder
	for _, face := range fontFaces {
		fmt.Fprintf(
			&css,
			"@font-face{font-family:%q;font-style:normal;font-weight:100 900;font-display:swap;src:url(%s) format(\"woff2\")}\n",
			face.family,
			dataURI("font/woff2", face.file),
		)
	}
	css.WriteString(mustRead("assets/tokens.gen.css"))
	css.WriteString(mustRead("page.css"))
	return css.String()
}

func contentSecurityPolicy(css, script string) string {
	return strings.Join([]string{
		"default-src 'none'",
		"style-src '" + sourceHash(css) + "'",
		"script-src '" + sourceHash(script) + "'",
		"img-src data:",
		"font-src data:",
		"base-uri 'none'",
		"form-action 'none'",
		"frame-ancestors 'none'",
	}, "; ")
}

func sourceHash(source string) string {
	sum := sha256.Sum256([]byte(source))
	return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
}

func dataURI(mediaType, name string) string {
	return "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString([]byte(mustRead(name)))
}

func mustRead(name string) string {
	data, err := files.ReadFile(name)
	if err != nil {
		panic("invariant: mcpoauthpage embeds " + name + ": " + err.Error())
	}
	return string(data)
}
