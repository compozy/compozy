package worktree

import (
	"bytes"
	"context"
	"errors"
)

// readGitRecords consumes complete NUL-delimited records. The streaming runner
// caps only its buffered copy, so a large index or tree still yields every path.
func (s *Service) readGitRecords(ctx context.Context, dir string, visit func([]byte) error, args ...string) error {
	_, err := s.readGitRecordsWithStderr(ctx, dir, visit, args...)
	return err
}

func (s *Service) readGitRecordsWithStderr(
	ctx context.Context, dir string, visit func([]byte) error, args ...string,
) ([]byte, error) {
	var pending []byte
	var parseErr error
	read := func(chunk []byte) {
		for len(chunk) > 0 && parseErr == nil {
			part, rest, complete := bytes.Cut(chunk, []byte{0})
			if len(pending)+len(part) >= maxGitOutputBytes {
				parseErr = errors.New("worktree: Git record exceeds the output limit")
				return
			}
			if !complete {
				pending = append(pending, part...)
				return
			}
			if len(pending) > 0 {
				part = append(pending, part...)
				pending = nil
			}
			parseErr = visit(part)
			chunk = rest
		}
	}
	var stderr []byte
	var err error
	if stream, ok := s.runner.(StreamingGitRunner); ok {
		_, stderr, err = stream.RunStreaming(ctx, dir, func(output GitOutput) {
			if output.Stream == GitOutputStdout {
				read(output.Chunk)
			}
		}, args...)
	} else {
		var stdout []byte
		stdout, stderr, err = s.runner.Run(ctx, dir, args...)
		if err == nil && len(stdout) >= maxGitOutputBytes {
			return stderr, errors.New("worktree: incomplete Git listing")
		}
		read(stdout)
	}
	if err != nil {
		return stderr, err
	}
	if parseErr != nil {
		return stderr, parseErr
	}
	if len(pending) != 0 {
		return stderr, errors.New("worktree: incomplete Git record")
	}
	return stderr, nil
}
