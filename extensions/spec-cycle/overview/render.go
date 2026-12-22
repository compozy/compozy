package overview

import (
	"errors"
	"io"
)

// Render writes page as one self-contained HTML document.
func Render(w io.Writer, page *Page) error {
	if page == nil {
		return errors.New("overview: render: nil page")
	}
	_, err := io.WriteString(w, "<!doctype html>")
	return err
}

// KnownIcon reports whether name is an embedded icon.
func KnownIcon(name string) bool {
	return false
}
