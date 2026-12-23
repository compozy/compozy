package core

import (
	"path"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/projectfiles"
)

// fetchDestinationEmpty is the Sec-Fetch-Dest value of fetch() and XHR, whose bytes a page can read.
const fetchDestinationEmpty = "empty"

var filePreviewDocumentKinds = []projectfiles.PreviewKind{
	projectfiles.PreviewKindDocument, projectfiles.PreviewKindImage, projectfiles.PreviewKindMedia,
	projectfiles.PreviewKindPDF, projectfiles.PreviewKindData,
}

// filePreviewDestinationKinds lists what each browser destination may load from the whole root.
var filePreviewDestinationKinds = map[string][]projectfiles.PreviewKind{
	"script":   {projectfiles.PreviewKindScript},
	"worker":   {projectfiles.PreviewKindScript},
	"style":    {projectfiles.PreviewKindStyle},
	"font":     {projectfiles.PreviewKindFont},
	"image":    {projectfiles.PreviewKindImage},
	"audio":    {projectfiles.PreviewKindMedia},
	"video":    {projectfiles.PreviewKindMedia},
	"track":    {projectfiles.PreviewKindTrack},
	"document": filePreviewDocumentKinds,
	"iframe":   filePreviewDocumentKinds,
}

// filePreviewReadableKinds lists what page code may read as data below the entry folder.
var filePreviewReadableKinds = []projectfiles.PreviewKind{
	projectfiles.PreviewKindData, projectfiles.PreviewKindImage, projectfiles.PreviewKindMedia,
	projectfiles.PreviewKindFont, projectfiles.PreviewKindTrack,
}

// filePreviewShares decides whether a response lets a CORS request of the page load name. CORS also
// gives the page the pixels of an image and the samples and cues of media, so these get it only below
// the entry folder. Elsewhere they load without CORS: shown, not read.
func filePreviewShares(destination, entry, name string) bool {
	switch destination {
	case "document", "iframe":
		return false
	case "script", "worker", "font", "style":
		// Modules and fonts load only with CORS, and bundlers link the stylesheet of a nested page with
		// crossorigin. The page can read the rules of a stylesheet, which is accepted.
		return true
	default:
		return filePreviewBelowEntry(entry, name)
	}
}

// filePreviewAllows decides whether destination may load name. entry is the previewed file on the
// same side of any symlink as name. An unknown destination gets the readable-data rule.
func filePreviewAllows(destination, entry, name string) bool {
	_, kind, ok := projectfiles.PreviewMediaType(name)
	if !ok {
		return false
	}
	if kinds, listed := filePreviewDestinationKinds[destination]; listed {
		return slices.Contains(kinds, kind)
	}
	// The page already holds its own markup, and a browser without Fetch Metadata still has to open it.
	return name == entry ||
		filePreviewBelowEntry(entry, name) && slices.Contains(filePreviewReadableKinds, kind)
}

// filePreviewBelowEntry reports whether name is entry, or is in its folder or below without a hidden
// segment on the way.
func filePreviewBelowEntry(entry, name string) bool {
	if name == entry {
		return true
	}
	below := name
	if dir := path.Dir(entry); dir != "." {
		var ok bool
		if below, ok = strings.CutPrefix(name, dir+"/"); !ok {
			return false
		}
	}
	for segment := range strings.SplitSeq(below, "/") {
		if strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return true
}
