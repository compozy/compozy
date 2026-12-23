package core

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/projectfiles"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

const (
	// filePreviewScanBytes is the first part of a page that is searched for the insertion point.
	filePreviewScanBytes = 64 << 10
	// filePreviewPreambleBytes is added to it for a page whose markup before that point is longer.
	filePreviewPreambleBytes = 1 << 20
	// filePreviewCharsetBytes is how far a browser looks for a declared encoding.
	filePreviewCharsetBytes = 1024

	utf8ByteOrderMark   = "\xef\xbb\xbf"
	utf8HTMLContentType = "text/html; charset=utf-8"
)

// filePreviewStorageScript replaces the storage that an opaque origin denies with in-memory storage.
// Many pages stop at the first access otherwise.
const filePreviewStorageScript = `(function(){` +
	`function create(){var items=new Map();var api={` +
	`getItem:function(k){k=String(k);return items.has(k)?items.get(k):null},` +
	`setItem:function(k,v){items.set(String(k),String(v))},` +
	`removeItem:function(k){items.delete(String(k))},` +
	`clear:function(){items.clear()},` +
	`key:function(i){var keys=Array.from(items.keys());return i in keys?keys[i]:null}};` +
	`return new Proxy(api,{` +
	`get:function(t,k){if(k==="length")return items.size;if(typeof k==="symbol"||k in t)return t[k];return items.get(k)},` +
	`set:function(t,k,v){items.set(String(k),String(v));return true},` +
	`has:function(t,k){return k==="length"||k in t||items.has(k)},` +
	`deleteProperty:function(t,k){items.delete(k);return true},` +
	`ownKeys:function(){return Array.from(items.keys())},` +
	`getOwnPropertyDescriptor:function(t,k){return items.has(k)?` +
	`{value:items.get(k),writable:true,enumerable:true,configurable:true}:undefined}})}` +
	`["localStorage","sessionStorage"].forEach(function(name){` +
	`try{if(window[name])return}catch(e){}` +
	`try{Object.defineProperty(window,name,{value:create(),configurable:true,enumerable:true})}catch(e){}})})();`

// filePreviewLinkScript keeps the page on screen when the operator follows a link in the app's frame,
// which has no popups and shows only this preview. A link that leaves the preview becomes a message to
// the app, which opens it. A link of the preview that asks for a new tab opens in the frame. It runs
// after the page's own handlers and respects them. A top-level tab and a nested frame keep their links.
const filePreviewLinkScript = `(function(){var app=window.parent;if(app===window||app!==window.top)return;` +
	`var root=/^.*?\/file-previews\/[^\/]+\//.exec(location.href);if(!root)return;` +
	`var xlink="http://www.w3.org/1999/xlink";` +
	`function isLink(n){return(n.localName==="a"||n.localName==="area")&&` +
	`(n.hasAttribute("href")||n.hasAttributeNS(xlink,"href"))}` +
	`function namesFrame(name){return Array.from(document.querySelectorAll("iframe,frame")).some(` +
	`function(f){return f.name===name})}` +
	`function follow(e){if(e.defaultPrevented||e.type==="auxclick"&&e.button!==1)return;` +
	`var link=e.composedPath().find(isLink),url;if(!link||link.isContentEditable)return;` +
	`try{url=new URL(link.hasAttribute("href")?link.getAttribute("href"):` +
	`link.getAttributeNS(xlink,"href"),link.baseURI)}catch(_){return}` +
	`var inside=url.href.indexOf(root[0])===0;` +
	`if(!inside&&!/^(https?|mailto):$/.test(url.protocol))return;` +
	`var newTab=e.type==="auxclick"||e.metaKey||e.ctrlKey||e.shiftKey;` +
	`var from=link.hasAttribute("target")?link:document.querySelector("base[target]");` +
	`var target=from&&from.getAttribute("target")||"_self";` +
	`if(!newTab&&namesFrame(target))return;` +
	`if(!inside){e.preventDefault();` +
	`app.postMessage({type:"compozy:preview-open-link",href:url.href},"*");return}` +
	`if(link.hasAttribute("download")||!newTab&&(target.toLowerCase()==="_self"||target===window.name))return;` +
	`e.preventDefault();location.href=url.href}` +
	// Each event moves the listener behind the ones that the page added to the window.
	`["click","auxclick"].forEach(function(type){window.addEventListener(type,function(){` +
	`window.removeEventListener(type,follow);window.addEventListener(type,follow)},true)})})();`

// filePreviewScript removes its own element, so the page finds only its own markup.
const filePreviewScript = `<script>` + filePreviewStorageScript + filePreviewLinkScript +
	`if(document.currentScript)document.currentScript.remove()</script>`

var (
	// markupAttribute matches one attribute of a start tag, with its quoted or unquoted value.
	markupAttribute    = regexp.MustCompile(`([^\s/=]+)(?:\s*=\s*("[^"]*"|'[^']*'|[^\s"']\S*))?`)
	contentTypeCharset = regexp.MustCompile(`(?i)charset\s*=\s*["']?([^\s;"']+)`)
)

type filePreviewDocument struct {
	body        io.Reader
	contentType string
	// size is negative when the length is only known after the body is converted.
	size int64
}

// newFilePreviewDocument adds the preview script ahead of the page's own scripts. The declared
// encoding moves to the header because the script can push its meta element out of a browser's reach.
func newFilePreviewDocument(file projectfiles.OpenedFile) (filePreviewDocument, error) {
	source, size := io.LimitReader(file.Content, file.Size), file.Size
	head, err := readPreviewHead(source, filePreviewScanBytes)
	if err != nil {
		return filePreviewDocument{}, err
	}
	utf16 := bytes.HasPrefix(head, []byte("\xff\xfe")) || bytes.HasPrefix(head, []byte("\xfe\xff"))
	if utf16 {
		decoder := unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewDecoder()
		source, size = transform.NewReader(io.MultiReader(bytes.NewReader(head), source), decoder), -1
		if head, err = readPreviewHead(source, filePreviewScanBytes); err != nil {
			return filePreviewDocument{}, err
		}
	}
	contentType := utf8HTMLContentType
	if !utf16 {
		contentType = previewDocumentContentType(head)
	}
	at, cut := previewScriptOffset(head)
	if cut && len(head) == filePreviewScanBytes {
		more, err := readPreviewHead(source, filePreviewPreambleBytes)
		if err != nil {
			return filePreviewDocument{}, err
		}
		head = append(head, more...)
		at, _ = previewScriptOffset(head)
	}
	if size >= 0 {
		size += int64(len(filePreviewScript))
	}
	return filePreviewDocument{
		body: io.MultiReader(
			bytes.NewReader(head[:at]), strings.NewReader(filePreviewScript), bytes.NewReader(head[at:]), source,
		),
		contentType: contentType,
		size:        size,
	}, nil
}

func readPreviewHead(source io.Reader, limit int) ([]byte, error) {
	head := make([]byte, limit)
	n, err := io.ReadFull(source, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("api: read preview document: %w", err)
	}
	return head[:n], nil
}

func previewDocumentContentType(head []byte) string {
	if bytes.HasPrefix(head, []byte(utf8ByteOrderMark)) {
		return utf8HTMLContentType
	}
	if charset := previewDeclaredCharset(head[:min(len(head), filePreviewCharsetBytes)]); charset != "" {
		// A page that declares UTF-16 in readable markup is not UTF-16; browsers read it as UTF-8.
		if strings.HasPrefix(charset, "utf-16") {
			charset = "utf-8"
		}
		return "text/html; charset=" + charset
	}
	sample := head
	if len(head) == filePreviewScanBytes {
		// The scan limit can cut the last character.
		for cut := 0; cut < utf8.UTFMax-1 && !utf8.Valid(sample); cut++ {
			sample = sample[:len(sample)-1]
		}
	}
	if utf8.Valid(sample) {
		return utf8HTMLContentType
	}
	return "text/html"
}

// previewDeclaredCharset returns the encoding of the first meta element that declares a known one.
func previewDeclaredCharset(doc []byte) string {
	for {
		start := bytes.IndexByte(doc, '<')
		if start < 0 {
			return ""
		}
		doc = doc[start:]
		length := 1
		switch {
		case bytes.HasPrefix(doc, []byte("<!--")):
			length = markupCommentLength(doc)
		case len(doc) > 1 && isASCIILetter(doc[1]):
			length = openTagEnd(doc, 1)
		}
		if length == 0 {
			return ""
		}
		if _, meta := skipOpenTag(doc, 0, "meta"); meta {
			if charset := metaCharset(doc[len("<meta") : length-1]); charset != "" {
				return charset
			}
		}
		doc = doc[length:]
	}
}

// metaCharset returns the name of the encoding that the attributes of a meta element declare.
func metaCharset(markup []byte) string {
	attributes := map[string]string{}
	for _, match := range markupAttribute.FindAllSubmatch(markup, -1) {
		name := strings.ToLower(string(match[1]))
		if _, repeated := attributes[name]; !repeated {
			attributes[name] = strings.Trim(string(match[2]), `"'`)
		}
	}
	label, declared := attributes["charset"]
	if !declared && strings.EqualFold(attributes["http-equiv"], "content-type") {
		if match := contentTypeCharset.FindStringSubmatch(attributes["content"]); match != nil {
			label = match[1]
		}
	}
	known, err := htmlindex.Get(label)
	if err != nil {
		return ""
	}
	name, err := htmlindex.Name(known)
	if err != nil {
		return ""
	}
	return name
}

// previewScriptOffset finds the first position after the doctype, which must stay first to keep
// standards mode, and inside the html and head elements when the page writes them. cut reports that
// doc ends before the markup that decides the position.
func previewScriptOffset(doc []byte) (at int, cut bool) {
	if bytes.HasPrefix(doc, []byte(utf8ByteOrderMark)) {
		at = len(utf8ByteOrderMark)
	}
	at = skipMarkupPreamble(doc, at)
	if end, ok := skipOpenTag(doc, at, "html"); ok {
		at = skipMarkupPreamble(doc, end)
	}
	if end, ok := skipOpenTag(doc, at, "head"); ok {
		return end, false
	}
	return at, endsInsideMarkup(doc[at:])
}

// endsInsideMarkup reports whether rest, which follows a preamble, is empty or starts with markup
// that does not end in it.
func endsInsideMarkup(rest []byte) bool {
	// The preamble includes each complete comment, doctype and processing instruction.
	if len(rest) == 0 || bytes.HasPrefix(rest, []byte("<!")) || bytes.HasPrefix(rest, []byte("<?")) {
		return true
	}
	return rest[0] == '<' && bytes.IndexByte(rest, '>') < 0
}

// skipMarkupPreamble passes whitespace, comments, the doctype and processing instructions.
func skipMarkupPreamble(doc []byte, at int) int {
	for {
		for at < len(doc) && isMarkupSpace(doc[at]) {
			at++
		}
		rest := doc[at:]
		var length int
		switch {
		case bytes.HasPrefix(rest, []byte("<!--")):
			length = markupCommentLength(rest)
		case bytes.HasPrefix(rest, []byte("<!")), bytes.HasPrefix(rest, []byte("<?")):
			length = bytes.IndexByte(rest, '>') + 1
		}
		if length == 0 {
			return at
		}
		at += length
	}
}

// markupCommentLength returns 0 for a comment that does not end in rest.
func markupCommentLength(rest []byte) int {
	const open = len("<!--")
	body := rest[open:]
	// "<!-->" and "<!--->" are complete, empty comments.
	for _, end := range []string{">", "->"} {
		if bytes.HasPrefix(body, []byte(end)) {
			return open + len(end)
		}
	}
	length := 0
	for _, end := range []string{"-->", "--!>"} {
		if index := bytes.Index(body, []byte(end)); index >= 0 {
			if total := open + index + len(end); length == 0 || total < length {
				length = total
			}
		}
	}
	return length
}

// skipOpenTag returns the position after the start tag of name when doc has one at at.
func skipOpenTag(doc []byte, at int, name string) (int, bool) {
	next := at + 1 + len(name)
	if next >= len(doc) || doc[at] != '<' || !strings.EqualFold(string(doc[at+1:next]), name) ||
		(!isMarkupSpace(doc[next]) && doc[next] != '>' && doc[next] != '/') {
		return 0, false
	}
	end := openTagEnd(doc, next)
	return end, end > 0
}

// openTagEnd returns the position after the start tag that contains next, or 0 when the tag does not
// end in doc. A quoted attribute value can contain any markup.
func openTagEnd(doc []byte, next int) int {
	var quote, previous byte
	for ; next < len(doc); next++ {
		char := doc[next]
		switch {
		case quote != 0:
			if char == quote {
				quote = 0
			}
		case char == '>':
			return next + 1
		case (char == '"' || char == '\'') && previous == '=':
			quote = char
		}
		if !isMarkupSpace(char) {
			previous = char
		}
	}
	return 0
}

func isASCIILetter(char byte) bool {
	return char|0x20 >= 'a' && char|0x20 <= 'z'
}

func isMarkupSpace(char byte) bool {
	return char == ' ' || char == '\t' || char == '\n' || char == '\r' || char == '\f'
}
