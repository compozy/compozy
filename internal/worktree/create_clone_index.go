package worktree

import (
	"bytes"
	"crypto/sha1" // #nosec G505 -- Git object identity, not an authentication primitive.
	"encoding/binary"
	"errors"
	"path"
	"strings"
)

var errIndexUnsupported = errors.New("worktree: unsupported index")

type indexEntry struct {
	offset     int
	executable bool
	regular    bool
	gitlink    bool
	objectID   [sha1.Size]byte
	path       string
}

type indexStat struct {
	ctimeSec, ctimeNsec, mtimeSec, mtimeNsec uint32
	dev, ino, uid, gid, size                 uint32
}

func parseIndexFiles(raw []byte) ([]indexEntry, error) {
	if len(raw) < 32 || string(raw[:4]) != "DIRC" || binary.BigEndian.Uint32(raw[4:8]) != 2 {
		return nil, errIndexUnsupported
	}
	end := len(raw) - sha1.Size
	sum := sha1.Sum(raw[:end]) // #nosec G401 -- Git requires SHA-1 for this object or index format.
	if !bytes.Equal(sum[:], raw[end:]) {
		return nil, errIndexUnsupported
	}
	count := binary.BigEndian.Uint32(raw[8:12])
	entries := make([]indexEntry, 0)
	offset := 12
	for range count {
		if offset+62 >= end {
			return nil, errIndexUnsupported
		}
		flags := binary.BigEndian.Uint16(raw[offset+60 : offset+62])
		if flags&0x4000 != 0 || flags&0x3000 != 0 {
			return nil, errIndexUnsupported
		}
		length := bytes.IndexByte(raw[offset+62:end], 0)
		if length < 0 {
			return nil, errIndexUnsupported
		}
		name := string(raw[offset+62 : offset+62+length])
		if !validCloneIndexPath(name) {
			return nil, errIndexUnsupported
		}
		mode := binary.BigEndian.Uint32(raw[offset+24 : offset+28])
		entry := indexEntry{
			offset: offset, executable: mode == 0o100755, path: name,
			regular: mode == 0o100644 || mode == 0o100755, gitlink: mode == 0o160000,
		}
		copy(entry.objectID[:], raw[offset+40:offset+60])
		entries = append(entries, entry)
		offset += (62 + length + 1 + 7) &^ 7
		if offset > end {
			return nil, errIndexUnsupported
		}
	}
	return entries, nil
}

func validCloneIndexPath(name string) bool {
	if name == "" || path.IsAbs(name) || path.Clean(name) != name ||
		strings.HasPrefix(name, "../") || strings.Contains(name, "\\") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}

	return true
}

func recordIndexStat(raw []byte, entry indexEntry, stat indexStat) {
	values := []uint32{stat.ctimeSec, stat.ctimeNsec, stat.mtimeSec, stat.mtimeNsec, stat.dev, stat.ino}
	for i, v := range values {
		binary.BigEndian.PutUint32(raw[entry.offset+i*4:], v)
	}
	for i, v := range []uint32{stat.uid, stat.gid, stat.size} {
		binary.BigEndian.PutUint32(raw[entry.offset+28+i*4:], v)
	}
}

func sealIndex(raw []byte) {
	sum := sha1.Sum(raw[:len(raw)-sha1.Size]) // #nosec G401 -- Git requires SHA-1 for this object or index format.
	copy(raw[len(raw)-sha1.Size:], sum[:])
}
