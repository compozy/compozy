package projectfiles

import (
	"context"
	"errors"
	"io"
	"os"
	"time"
)

type RootKind string

const (
	RootKindWorkspace RootKind = "workspace"
	RootKindWorktree  RootKind = "worktree"
)

type RootRef struct{ WorkspaceID, WorktreeID, SessionID string }
type Root struct {
	Kind                                                                 RootKind
	WorkspaceID, WorktreeID, Name, Branch, BaseRef, CreatedHead, AbsPath string
}
type RootResolver interface {
	Resolve(context.Context, RootRef) (Root, error)
}
type EntryKind string

const (
	EntryKindFile      EntryKind = "file"
	EntryKindDirectory EntryKind = "directory"
)

type GitStatus string
type Entry struct {
	Name, Path                  string
	Kind                        EntryKind
	Size                        int64
	Symlink, Ignored, Sensitive bool
	GitStatus                   GitStatus
	ContainsChanges             bool
}
type Listing struct {
	Root                         Root
	Path                         string
	Entries                      []Entry
	Truncated, StatusUnavailable bool
}
type ContentKind string

const (
	ContentKindText      ContentKind = "text"
	ContentKindImage     ContentKind = "image"
	ContentKindBinary    ContentKind = "binary"
	ContentKindSensitive ContentKind = "sensitive"
)

type Content struct {
	Path                      string
	Kind                      ContentKind
	Size                      int64
	Language, Text, ImageMIME string
	ImageData                 []byte
	Sensitive, Truncated      bool
	// Revision is opaque and changes with the returned body, or with the file's size, modification
	// time or target when the body is cut or absent. It is empty for a gated sensitive file.
	Revision string
}
type Reader interface {
	List(context.Context, Root, string, ListOptions) (Listing, error)
	Read(context.Context, Root, string, ReadOptions) (Content, error)
}

// OpenedFile is a confined regular file opened for streaming; the caller closes Content.
// ResolvedPath is the root-relative slash path of the file behind any symlink in Path.
type OpenedFile struct {
	Content      io.ReadSeekCloser
	Path         string
	ResolvedPath string
	Size         int64
	ModTime      time.Time
}

// FileFacts identifies one state of a confined file without its content. The zero value stands for
// a path that Open refuses, such as a missing file.
type FileFacts struct {
	ResolvedPath string
	Size         int64
	ModTimeNanos int64
}

// Facts returns the state of the file at the time it was opened.
func (f OpenedFile) Facts() FileFacts {
	return FileFacts{ResolvedPath: f.ResolvedPath, Size: f.Size, ModTimeNanos: f.ModTime.UnixNano()}
}

type ListOptions struct{ ShowIgnored, Refresh bool }

// ReadOptions configures one read. Inspect receives the verified open file, its facts and the bytes
// read, so a caller can identify that same file without a second read. It must not keep data, and it
// does not run for a sensitive file without Reveal.
type ReadOptions struct {
	Reveal  bool
	Inspect func(file *os.File, info os.FileInfo, data []byte) error
}

var (
	ErrInvalidPath     = errors.New("projectfiles: invalid path")
	ErrPathOutsideRoot = errors.New("projectfiles: path outside root")
	ErrPathDenied      = errors.New("projectfiles: path denied")
	ErrNotFound        = errors.New("projectfiles: not found")
	ErrNotADirectory   = errors.New("projectfiles: not a directory")
	ErrNotAFile        = errors.New("projectfiles: not a file")
	ErrRootUnavailable = errors.New("projectfiles: root unavailable")
	ErrRootNotFound    = errors.New("projectfiles: root not found")
	ErrSensitive       = errors.New("projectfiles: sensitive file")
)
