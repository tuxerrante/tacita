package gitlog

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
)

const (
	treeOperation = "listing commit tree"
	treeRecord    = "tree entry"

	treeHeaderTerminator = '\t'
	symlinkMode          = "120000"
	regularModePrefix    = "100"
	blobType             = "blob"
	commitType           = "commit"
	noObjectSize         = "-"
	unreadableObjectSize = "BAD"

	// maxObjectSizeDigits is the length of the largest 64-bit decimal size.
	maxObjectSizeDigits = 20
	// minTreeSizeField is the width `ls-tree -l` right-aligns a size to.
	minTreeSizeField = 7
)

// TreeEntryKind says what a listed tree entry is, which decides whether its
// blob holds file contents.
type TreeEntryKind uint8

const (
	// RegularFileEntry is a file, executable or not. Its blob holds the file's
	// contents.
	RegularFileEntry TreeEntryKind = iota + 1
	// SymlinkEntry is a symbolic link. Its blob holds the link's target path,
	// not file contents, so it is path evidence only: the target is never
	// resolved, followed, or read.
	SymlinkEntry
)

func (k TreeEntryKind) String() string {
	switch k {
	case RegularFileEntry:
		return "regular-file"
	case SymlinkEntry:
		return "symlink"
	default:
		return "unknown"
	}
}

// TreeEntry is one file or symbolic link in a commit's tree.
//
// Path is the raw repository-relative path. It is not required to be valid
// UTF-8 and may contain spaces, tabs, and newlines. Blob and Size identify the
// entry's blob and its length in bytes, as Git recorded them, so a caller can
// decide whether to read it without another Git process. Only a
// [RegularFileEntry] is a readable file.
type TreeEntry struct {
	Path string
	Kind TreeEntryKind
	Blob ObjectID
	Size uint64
}

// EachTreeEntry streams the complete tree of commit and calls visit once for
// each file and symbolic link, in the order Git lists them. For a well-formed
// tree that is ascending byte order of the full path; the order and the
// uniqueness of paths are the repository's, and are not verified.
//
// commit must be a complete lowercase object ID, normally one [ResolveCommit]
// returned. An object ID that does not name a commit is a Git failure.
//
// The listing reads tree objects and blob sizes only: no blob contents, no
// worktree, and no index. A path with a segment that is exactly `vendor` and a
// gitlink are never visited. They are counted in the returned diagnostics as
// path-scope `vendor_path` and `gitlink_path` exclusions, and a vendored
// gitlink counts only as `vendor_path`. Diagnostics are complete only when the
// error is nil.
//
// Nothing is retained across entries, so the caller owns every budget on what
// it keeps. An error from visit stops the listing, is returned unchanged, and
// leaves no Git process behind. The whole listing is bounded by the streamed
// Git output limit. A blob or tree the listing needs but the repository does
// not hold is reported as [ErrIncompleteRepository] when Git's own
// machine-readable diagnostic confirms it, and as a Git failure otherwise.
func (r *Repository) EachTreeEntry(
	ctx context.Context,
	commit string,
	visit func(TreeEntry) error,
) (Diagnostics, error) {
	return r.eachTreeEntry(ctx, commit, visit, maxStreamOutput)
}

// eachTreeEntry carries the output limit explicitly so a test can reach it
// without building a repository the size of the frozen cap.
func (r *Repository) eachTreeEntry(
	ctx context.Context,
	commit string,
	visit func(TreeEntry) error,
	outputLimit int,
) (Diagnostics, error) {
	id, err := parseObjectID(commit)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}

	// The long format is used rather than `--format`, whose `%(path)` stays
	// C-quoted under `-z`. The `^{commit}` peel refuses a bare tree or blob ID.
	bound, err := r.bind(
		"ls-tree",
		"-r",
		"-l",
		"-z",
		"--full-tree",
		id.String()+"^{commit}",
	)
	if err != nil {
		return nil, err
	}

	decoder := &treeDecoder{visit: visit, diagnostics: Diagnostics{}}
	err = runStreaming(ctx, treeOperation, nil, outputLimit, decoder.decode, bound...)
	if err != nil {
		if decoder.stopped {
			// The visitor's own failure says nothing about the repository.
			return nil, err
		}
		// Unlike the first-parent walk, the diagnostic walks objects, but only
		// this commit's trees and blobs: exactly what the listing reads.
		return nil, r.classifyTraversalFailure(ctx, id, err, "commit tree", "--objects", "--no-walk")
	}

	return decoder.diagnostics, nil
}

// treeDecoder turns the NUL-framed `ls-tree -r -l -z` stream into entries. It
// holds one entry at a time.
type treeDecoder struct {
	visit       func(TreeEntry) error
	diagnostics Diagnostics
	// stopped records that visit ended the stream, so its error is not
	// mistaken for a failure of the listing.
	stopped bool
}

func (d *treeDecoder) decode(source io.Reader) error {
	reader := bufio.NewReader(source)

	for {
		// The header is Git's own text and never holds a path byte, so it is
		// read whole. A stream without a tab inside the reader's buffer is not
		// a tree listing.
		header, err := reader.ReadSlice(treeHeaderTerminator)
		switch {
		case err == nil:
		case errors.Is(err, io.EOF) && len(header) == 0:
			return nil
		case errors.Is(err, bufio.ErrBufferFull):
			return fmt.Errorf("%w: %s header has no terminator", ErrMalformedGitOutput, treeRecord)
		default:
			return fmt.Errorf("%w: %s ended mid-header: %w", errTruncatedStream, treeRecord, err)
		}

		entry, gitlink, err := parseTreeHeader(header[:len(header)-1])
		if err != nil {
			return err
		}

		path, err := readPath(reader, treeRecord)
		if err != nil {
			return err
		}

		switch {
		case isVendorPath(path):
			d.diagnostics.record(PathScope, VendorPathReason, 1)
		case gitlink:
			d.diagnostics.record(PathScope, GitlinkPathReason, 1)
		default:
			entry.Path = path
			if err := d.visit(entry); err != nil {
				d.stopped = true
				return err
			}
		}
	}
}

// parseTreeHeader validates the fixed part of one long-format entry,
// `<mode> <type> <oid> <size>`, and reports whether it is a gitlink. The size
// is right-aligned to seven bytes and is `-` for a gitlink.
//
// A blob whose size Git could not read is a failure of the repository rather
// than of the grammar, so it is reported as a Git failure that names the blob.
func parseTreeHeader(header []byte) (TreeEntry, bool, error) {
	var entry TreeEntry

	mode, rest, found := bytes.Cut(header, []byte{fieldSeparator})
	if !found || len(mode) != modeLength || !isOctalMode(mode) {
		return entry, false, fmt.Errorf("%w: %s mode is not six octal digits", ErrMalformedGitOutput, treeRecord)
	}
	objectType, rest, found := bytes.Cut(rest, []byte{fieldSeparator})
	if !found || len(rest) < sha1HexLength+1 || rest[sha1HexLength] != fieldSeparator {
		return entry, false, fmt.Errorf("%w: %s fields are not space separated", ErrMalformedGitOutput, treeRecord)
	}
	if !isObjectID(rest[:sha1HexLength]) {
		return entry, false, fmt.Errorf("%w: %s object ID is malformed", ErrMalformedGitOutput, treeRecord)
	}
	copy(entry.Blob[:], rest[:sha1HexLength])
	field := rest[sha1HexLength+1:]
	size := bytes.TrimLeft(field, string(fieldSeparator))
	if len(field) != max(minTreeSizeField, len(size)) {
		return entry, false, fmt.Errorf("%w: %s size is not right-aligned", ErrMalformedGitOutput, treeRecord)
	}

	switch {
	case string(objectType) == commitType && string(mode) == gitlinkMode:
		if string(size) != noObjectSize {
			return entry, false, fmt.Errorf("%w: gitlink %s reports a size", ErrMalformedGitOutput, treeRecord)
		}
		return TreeEntry{}, true, nil
	case string(objectType) == blobType && string(mode) == symlinkMode:
		entry.Kind = SymlinkEntry
	case string(objectType) == blobType && string(mode[:len(regularModePrefix)]) == regularModePrefix:
		entry.Kind = RegularFileEntry
	default:
		return entry, false, fmt.Errorf(
			"%w: %s has mode %s and type %q",
			ErrMalformedGitOutput,
			treeRecord,
			mode,
			objectType,
		)
	}

	if string(size) == unreadableObjectSize {
		return entry, false, &GitError{
			Operation: treeOperation,
			Err:       fmt.Errorf("blob %s has no readable size", entry.Blob),
		}
	}
	blobSize, err := parseObjectSize(size)
	if err != nil {
		return entry, false, fmt.Errorf("%w: %s size: %w", ErrMalformedGitOutput, treeRecord, err)
	}
	entry.Size = blobSize

	return entry, false, nil
}

// parseObjectSize accepts one decimal object size without a sign or leading
// zeros.
func parseObjectSize(digits []byte) (uint64, error) {
	if len(digits) == 0 || len(digits) > maxObjectSizeDigits {
		return 0, fmt.Errorf("object size is %d bytes long", len(digits))
	}
	for _, b := range digits {
		if b < '0' || b > '9' {
			return 0, errors.New("object size is not decimal")
		}
	}
	if digits[0] == '0' && len(digits) > 1 {
		return 0, errors.New("object size has a leading zero")
	}

	size, err := strconv.ParseUint(string(digits), 10, 64)
	if err != nil {
		return 0, errors.New("object size exceeds 64 bits")
	}

	return size, nil
}
