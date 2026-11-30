package gitlog

import (
	"bytes"
	"errors"
	"fmt"
)

var (
	// ErrInvalidInput identifies an empty repository path or revision.
	ErrInvalidInput = errors.New("invalid input")
	// ErrNotARepository identifies a path that is neither a worktree nor a bare
	// repository, which Git would otherwise resolve against an ancestor.
	ErrNotARepository = errors.New("not a Git repository")
	// ErrUnsupportedOS identifies an operating system outside the frozen boundary.
	ErrUnsupportedOS = errors.New("unsupported operating system")
	// ErrUnsupportedArchitecture identifies a CPU architecture outside the frozen boundary.
	ErrUnsupportedArchitecture = errors.New("unsupported architecture")
	// ErrUnsupportedGitVersion identifies an installed Git older than the frozen minimum.
	ErrUnsupportedGitVersion = errors.New("unsupported Git version")
	// ErrUnsupportedObjectFormat identifies a repository that does not use SHA-1.
	ErrUnsupportedObjectFormat = errors.New("unsupported object format")
	// ErrIncompleteRepository identifies a repository whose local objects are
	// known to be incomplete, or that would fetch objects during traversal.
	ErrIncompleteRepository = errors.New("incomplete repository")
	// ErrMalformedGitOutput identifies output that violates a command's fixed grammar.
	ErrMalformedGitOutput = errors.New("malformed Git output")
	// ErrGitFailure identifies a Git process that could not start or exited unsuccessfully.
	ErrGitFailure = errors.New("git command failed")
	// ErrGitOutputLimit identifies bounded Git output that exceeded its operation limit.
	ErrGitOutputLimit = errors.New("git output limit exceeded")
	// ErrEventLimit identifies history larger than the frozen scan budget.
	ErrEventLimit = errors.New("integration event limit exceeded")
	// ErrPathIdentityLimit identifies too many distinct eligible paths in one run.
	ErrPathIdentityLimit = errors.New("distinct path identity limit exceeded")
	// ErrComponentIdentityLimit identifies too many distinct eligible components in one run.
	ErrComponentIdentityLimit = errors.New("distinct component identity limit exceeded")
	// ErrNotABlob identifies an object ID that names a commit, tree, or tag
	// where file contents were requested.
	ErrNotABlob = errors.New("object is not a blob")
	// ErrBlobSizeLimit identifies a blob larger than the caller's byte limit.
	ErrBlobSizeLimit = errors.New("blob size limit exceeded")

	// errEndOfStream marks the one position where a streamed grammar may end.
	// It never reaches a caller.
	errEndOfStream = errors.New("gitlog: end of stream")
	// errTruncatedStream marks output that stopped mid-record. It is reported
	// only when Git itself exited successfully, because a Git failure explains
	// the truncation better than the grammar does.
	errTruncatedStream = fmt.Errorf("%w: truncated stream", ErrMalformedGitOutput)

	// errUninitializedRepository identifies a Repository that Open did not
	// produce. It is a caller defect rather than invalid input, so it is not
	// part of the package's public error vocabulary, but the guard still returns
	// an error instead of panicking: every failure in this package is rendered
	// once at the CLI boundary.
	errUninitializedRepository = errors.New("gitlog: repository was not returned by Open")
)

// GitError reports a failed Git operation without rendering repository-controlled
// stderr. Stderr returns the bounded diagnostic for an operational consumer.
type GitError struct {
	Operation string
	Err       error
	stderr    []byte
}

func (e *GitError) Error() string {
	return fmt.Sprintf("%s: %v", e.Operation, e.Err)
}

func (e *GitError) Unwrap() error {
	return e.Err
}

func (e *GitError) Is(target error) bool {
	return target == ErrGitFailure
}

// Stderr returns a copy of the bounded Git diagnostic.
func (e *GitError) Stderr() []byte {
	return bytes.Clone(e.stderr)
}

// OutputLimitError reports which bounded stream exceeded its limit.
type OutputLimitError struct {
	Operation string
	Stream    string
	Limit     int
}

func (e *OutputLimitError) Error() string {
	return fmt.Sprintf("%s: %s exceeded %d bytes", e.Operation, e.Stream, e.Limit)
}

func (e *OutputLimitError) Is(target error) bool {
	return target == ErrGitOutputLimit
}

// EventLimitError reports history larger than the frozen scan budget. The run
// fails rather than analyzing a prefix of the chain, which would silently change
// what the report describes.
type EventLimitError struct {
	Limit int
}

func (e *EventLimitError) Error() string {
	return fmt.Sprintf("first-parent chain exceeds %d integration events", e.Limit)
}

func (e *EventLimitError) Is(target error) bool {
	return target == ErrEventLimit
}

// PathIdentityLimitError reports a repository run whose eligible transactions
// introduced more distinct paths than the frozen global budget.
type PathIdentityLimitError struct {
	Observed int
	Limit    int
}

func (e *PathIdentityLimitError) Error() string {
	return fmt.Sprintf("distinct path identities reached %d, limit %d", e.Observed, e.Limit)
}

func (e *PathIdentityLimitError) Is(target error) bool {
	return target == ErrPathIdentityLimit
}

// ComponentIdentityLimitError reports a repository run whose eligible
// transactions introduced more distinct components than the frozen global
// budget.
type ComponentIdentityLimitError struct {
	Observed int
	Limit    int
}

func (e *ComponentIdentityLimitError) Error() string {
	return fmt.Sprintf("distinct component identities reached %d, limit %d", e.Observed, e.Limit)
}

func (e *ComponentIdentityLimitError) Is(target error) bool {
	return target == ErrComponentIdentityLimit
}

// ObjectTypeError reports an object that exists but is not a blob. Type is one
// of Git's own object type names, never repository-controlled text.
type ObjectTypeError struct {
	ID   ObjectID
	Type string
}

func (e *ObjectTypeError) Error() string {
	return fmt.Sprintf("object %s is a %s, want a blob", e.ID, e.Type)
}

func (e *ObjectTypeError) Is(target error) bool {
	return target == ErrNotABlob
}

// BlobSizeLimitError reports a blob whose recorded size exceeds the caller's
// limit. The blob's contents were not read.
type BlobSizeLimitError struct {
	ID    ObjectID
	Size  uint64
	Limit int
}

func (e *BlobSizeLimitError) Error() string {
	return fmt.Sprintf("blob %s is %d bytes, limit %d", e.ID, e.Size, e.Limit)
}

func (e *BlobSizeLimitError) Is(target error) bool {
	return target == ErrBlobSizeLimit
}
