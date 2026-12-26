package storagereport

import (
	"cmp"
	"slices"
)

type Totals struct {
	Partial   bool      `json:"partial"`
	FreeBytes int64     `json:"free_bytes"`
	Objects   []Object  `json:"objects"`
	Content   []Content `json:"content,omitempty"`
}

func combine(samples []Sample, partial bool) Totals {
	totals := Totals{Partial: partial, Objects: []Object{}}
	objects := map[[2]string]Object{}
	content := map[string]Content{}
	for _, s := range samples {
		totals.FreeBytes += s.FreePages * s.PageSize
		for _, object := range s.Objects {
			key := [2]string{object.Kind, object.Name}
			previous := objects[key]
			object.Bytes += previous.Bytes
			object.LowerBound = object.LowerBound || previous.LowerBound
			objects[key] = object
		}
		for _, entry := range s.Content {
			previous := content[entry.Type]
			entry.Bytes += previous.Bytes
			entry.Rows += previous.Rows
			content[entry.Type] = entry
		}
	}
	for _, object := range objects {
		totals.Objects = append(totals.Objects, object)
	}
	for _, entry := range content {
		totals.Content = append(totals.Content, entry)
	}
	sortObjects(totals.Objects, partial)
	sortContent(totals.Content, partial)
	return totals
}

func sortObjects(objects []Object, partial bool) {
	slices.SortFunc(objects, func(a, b Object) int {
		if !partial && a.Bytes != b.Bytes {
			return cmp.Compare(b.Bytes, a.Bytes)
		}
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
	})
}

func sortContent(entries []Content, partial bool) {
	slices.SortFunc(entries, func(a, b Content) int {
		if !partial && a.Bytes != b.Bytes {
			return cmp.Compare(b.Bytes, a.Bytes)
		}
		return cmp.Compare(a.Type, b.Type)
	})
}
