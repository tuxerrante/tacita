package gitlog

import (
	"bytes"
	"context"
	"fmt"
)

// ReadBlob returns the exact bytes of the blob id when it holds at most limit
// bytes. A blob of exactly limit bytes is returned.
//
// The object's type and size are read first, from one fixed-grammar query, so
// nothing larger than limit is ever requested from Git: an object that is not
// a blob fails with [ErrNotABlob], and a larger blob fails with
// [ErrBlobSizeLimit] and its recorded size, without its contents being read.
// An object the repository does not hold fails with [ErrIncompleteRepository].
// The read itself is bounded by the recorded size, and bytes of any other
// length are malformed output.
//
// id is read as an object, never as a path, so no text conversion, filter, or
// worktree file is involved. ReadBlob cannot tell what a blob is used for: the
// blob of a [SymlinkEntry] holds the link's target path, not file contents.
//
// limit must not be negative or exceed the streamed Git output limit.
func (r *Repository) ReadBlob(ctx context.Context, id ObjectID, limit int) ([]byte, error) {
	if !isObjectID(id[:]) {
		return nil, fmt.Errorf("%w: blob object ID is not complete lowercase hexadecimal", ErrInvalidInput)
	}
	if limit < 0 || limit > maxStreamOutput {
		return nil, fmt.Errorf("%w: blob limit %d is outside 0..%d", ErrInvalidInput, limit, maxStreamOutput)
	}

	stdin := append(bytes.Clone(id[:]), recordSeparator)
	output, err := r.runScalarInput(
		ctx,
		"checking blob",
		bytes.NewReader(stdin),
		maxScalarOutput,
		"cat-file",
		"--batch-check=%(objectname) %(objecttype) %(objectsize)",
	)
	if err != nil {
		return nil, err
	}

	size, err := parseBlobCheck(id, output)
	if err != nil {
		return nil, err
	}
	if size > uint64(limit) {
		return nil, &BlobSizeLimitError{ID: id, Size: size, Limit: limit}
	}

	// size is at most limit here, so it fits an int and bounds the read.
	readLimit := int(size) //nolint:gosec // G115: size <= limit, which is a non-negative int
	content, err := r.runScalar(ctx, "reading blob", readLimit, "cat-file", blobType, id.String())
	if err != nil {
		return nil, err
	}
	if uint64(len(content)) != size {
		return nil, fmt.Errorf(
			"%w: blob %s returned %d bytes, recorded size %d",
			ErrMalformedGitOutput,
			id,
			len(content),
			size,
		)
	}

	return content, nil
}

// parseBlobCheck decodes the one `cat-file --batch-check` record for id and
// returns the blob's size. The record is `<oid> missing` for an object the
// repository does not hold, and `<oid> <type> <size>` otherwise.
func parseBlobCheck(id ObjectID, output []byte) (uint64, error) {
	line, rest, found := bytes.Cut(output, []byte{recordSeparator})
	if !found || len(rest) != 0 {
		return 0, fmt.Errorf("%w: unexpected blob check framing", ErrMalformedGitOutput)
	}

	status, found := bytes.CutPrefix(line, append(bytes.Clone(id[:]), fieldSeparator))
	if !found {
		return 0, fmt.Errorf("%w: blob check does not name %s", ErrMalformedGitOutput, id)
	}
	if string(status) == missingObjectStatus {
		return 0, fmt.Errorf("%w: blob %s is unavailable", ErrIncompleteRepository, id)
	}

	objectType, digits, found := bytes.Cut(status, []byte{fieldSeparator})
	if !found {
		return 0, fmt.Errorf("%w: blob check has no size", ErrMalformedGitOutput)
	}
	size, err := parseObjectSize(digits)
	if err != nil {
		return 0, fmt.Errorf("%w: blob check: %w", ErrMalformedGitOutput, err)
	}

	switch string(objectType) {
	case blobType:
		return size, nil
	case commitType, "tag", "tree":
		return 0, &ObjectTypeError{ID: id, Type: string(objectType)}
	default:
		return 0, fmt.Errorf("%w: blob check has an unknown object type", ErrMalformedGitOutput)
	}
}
