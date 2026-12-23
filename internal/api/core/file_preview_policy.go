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

func filePreviewNavigation(destination string) bool {
	return destination == "document" || destination == "iframe"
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
	if name == entry {
		return true
	}
	below := name
	if dir := path.Dir(entry); dir != "." {
		below, ok = strings.CutPrefix(name, dir+"/")
		if !ok {
			return false
		}
	}
	for segment := range strings.SplitSeq(below, "/") {
		if strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return slices.Contains(filePreviewReadableKinds, kind)
}
