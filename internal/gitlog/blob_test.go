package gitlog

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// TestReadBlobReturnsExactBytes covers contents a text-oriented reader would
// damage: no trailing newline, embedded NUL and newline bytes, non-UTF-8 data,
// and the empty blob.
func TestReadBlobReturnsExactBytes(t *testing.T) {
	repository, _ := newTestRepository(t)
	opened := openTestRepository(t, repository)

	for name, content := range map[string]string{
		"go.mod":            "module example.com/m\n\ngo 1.25\n",
		"no final newline":  "module example.com/m",
		"binary":            "\x00\n\xff\x00\n\n",
		"empty":             "",
		"looks like a size": "blob 5\n",
	} {
		t.Run(name, func(t *testing.T) {
			id := mustObjectID(t, hashObject(t, repository, content))

			got, err := opened.ReadBlob(t.Context(), id, len(content))
			if err != nil {
				t.Fatalf("ReadBlob() error = %v", err)
			}
			if string(got) != content {
				t.Errorf("ReadBlob() = %q, want %q", got, content)
			}
		})
	}
}

// TestReadBlobEnforcesTheLimit pins both sides of the boundary: a blob of
// exactly the limit is read, and one byte more is refused with its size.
func TestReadBlobEnforcesTheLimit(t *testing.T) {
	repository, _ := newTestRepository(t)
	opened := openTestRepository(t, repository)

	const limit = 1 << 20
	exact := strings.Repeat("a", limit)
	oversized := strings.Repeat("b", 2*limit+1)

	got, err := opened.ReadBlob(t.Context(), mustObjectID(t, hashObject(t, repository, exact)), limit)
	if err != nil {
		t.Fatalf("ReadBlob() at the limit error = %v", err)
	}
	if string(got) != exact {
		t.Errorf("ReadBlob() at the limit returned %d bytes, want %d", len(got), limit)
	}

	for _, content := range []string{exact + "a", oversized} {
		id := mustObjectID(t, hashObject(t, repository, content))

		got, err := opened.ReadBlob(t.Context(), id, limit)

		if !errors.Is(err, ErrBlobSizeLimit) {
			t.Fatalf("ReadBlob() of %d bytes error = %v, want ErrBlobSizeLimit", len(content), err)
		}
		if got != nil {
			t.Errorf("ReadBlob() of %d bytes returned %d bytes with its refusal", len(content), len(got))
		}
		var refused *BlobSizeLimitError
		if !errors.As(err, &refused) {
			t.Fatalf("ReadBlob() error = %v, want *BlobSizeLimitError", err)
		}
		want := BlobSizeLimitError{ID: id, Size: uint64(len(content)), Limit: limit}
		if *refused != want {
			t.Errorf("ReadBlob() refusal = %+v, want %+v", *refused, want)
		}
	}
}

// TestReadBlobRefusesOtherObjectTypes covers a caller that passes a tree or a
// commit ID, which `cat-file` would otherwise print or peel.
func TestReadBlobRefusesOtherObjectTypes(t *testing.T) {
	repository, head := newTestRepository(t)
	opened := openTestRepository(t, repository)
	runTestGit(t, "-C", repository, "-c", "user.name=Tacita Test",
		"-c", "user.email=tacita@example.invalid",
		"tag", "-a", "-m", "annotated", "v1", "HEAD:tracked.txt")

	for objectType, id := range map[string]string{
		"tree":   runTestGit(t, "-C", repository, "rev-parse", "HEAD^{tree}"),
		"commit": head,
		"tag":    runTestGit(t, "-C", repository, "rev-parse", "refs/tags/v1"),
	} {
		t.Run(objectType, func(t *testing.T) {
			_, err := opened.ReadBlob(t.Context(), mustObjectID(t, id), maxScalarOutput)

			if !errors.Is(err, ErrNotABlob) {
				t.Fatalf("ReadBlob() error = %v, want ErrNotABlob", err)
			}
			var mismatch *ObjectTypeError
			if !errors.As(err, &mismatch) || mismatch.Type != objectType || mismatch.ID.String() != id {
				t.Fatalf("ReadBlob() error = %v, want an ObjectTypeError for %s %s", err, objectType, id)
			}
		})
	}
}

// TestReadBlobReportsIncompleteRepository covers a blob removed after Open and
// an object ID the repository never held. Git reports both as `missing` in
// machine-readable output.
func TestReadBlobReportsIncompleteRepository(t *testing.T) {
	repository, _ := newTestRepository(t)
	opened := openTestRepository(t, repository)
	removed := hashObject(t, repository, "removed after Open")
	removeObject(t, repository, removed)

	for _, id := range []string{removed, strings.Repeat("0", sha1HexLength-1) + "1"} {
		_, err := opened.ReadBlob(t.Context(), mustObjectID(t, id), maxScalarOutput)

		if !errors.Is(err, ErrIncompleteRepository) {
			t.Errorf("ReadBlob(%s) error = %v, want ErrIncompleteRepository", id, err)
		}
		if errors.Is(err, ErrGitFailure) {
			t.Errorf("ReadBlob(%s) error = %v, also matches ErrGitFailure", id, err)
		}
	}
}

func TestReadBlobRejectsInvalidInput(t *testing.T) {
	repository, _ := newTestRepository(t)
	opened := openTestRepository(t, repository)
	id := mustObjectID(t, hashObject(t, repository, "content"))

	var upper ObjectID
	copy(upper[:], strings.Repeat("A", sha1HexLength))

	tests := []struct {
		name  string
		id    ObjectID
		limit int
	}{
		{name: "zero object ID", id: ObjectID{}, limit: 1},
		{name: "uppercase object ID", id: upper, limit: 1},
		{name: "negative limit", id: id, limit: -1},
		{name: "limit above the streamed output limit", id: id, limit: maxStreamOutput + 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := opened.ReadBlob(t.Context(), tt.id, tt.limit); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("ReadBlob() error = %v, want ErrInvalidInput", err)
			}
		})
	}
}

func TestReadBlobRefusesAnUnopenedRepository(t *testing.T) {
	var repo Repository
	_, err := repo.ReadBlob(t.Context(), mustObjectID(t, strings.Repeat("a", sha1HexLength)), 1)
	if !errors.Is(err, errUninitializedRepository) {
		t.Errorf("ReadBlob() error = %v, want errUninitializedRepository", err)
	}
}

func TestReadBlobReportsCallerCancellation(t *testing.T) {
	repository, _ := newTestRepository(t)
	opened := openTestRepository(t, repository)
	id := mustObjectID(t, hashObject(t, repository, "content"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := opened.ReadBlob(ctx, id, maxScalarOutput)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ReadBlob() error = %v, want context.Canceled", err)
	}
}

func TestParseBlobCheck(t *testing.T) {
	hex := strings.Repeat("a", sha1HexLength)
	id := mustObjectID(t, hex)

	for output, want := range map[string]uint64{
		hex + " blob 0\n":                    0,
		hex + " blob 1048576\n":              1 << 20,
		hex + " blob 18446744073709551615\n": 1<<64 - 1,
	} {
		got, err := parseBlobCheck(id, []byte(output))
		if err != nil || got != want {
			t.Errorf("parseBlobCheck(%q) = %d, %v, want %d", output, got, err, want)
		}
	}

	tests := []struct {
		name   string
		output string
		err    error
	}{
		{name: "missing object", output: hex + " missing\n", err: ErrIncompleteRepository},
		{name: "tree", output: hex + " tree 125\n", err: ErrNotABlob},
		{name: "commit", output: hex + " commit 200\n", err: ErrNotABlob},
		{name: "tag", output: hex + " tag 150\n", err: ErrNotABlob},
		{name: "empty output", output: "", err: ErrMalformedGitOutput},
		{name: "unterminated record", output: hex + " blob 5", err: ErrMalformedGitOutput},
		{name: "trailing record", output: hex + " blob 5\n" + hex + " blob 5\n", err: ErrMalformedGitOutput},
		{name: "another object", output: strings.Repeat("b", sha1HexLength) + " blob 5\n", err: ErrMalformedGitOutput},
		{name: "ambiguous object", output: hex + " ambiguous\n", err: ErrMalformedGitOutput},
		{name: "unknown type", output: hex + " blobby 5\n", err: ErrMalformedGitOutput},
		{name: "missing size", output: hex + " blob \n", err: ErrMalformedGitOutput},
		{name: "leading zero", output: hex + " blob 05\n", err: ErrMalformedGitOutput},
		{name: "negative size", output: hex + " blob -5\n", err: ErrMalformedGitOutput},
		{name: "size beyond 64 bits", output: hex + " blob 18446744073709551616\n", err: ErrMalformedGitOutput},
		{name: "extra field", output: hex + " blob 5 6\n", err: ErrMalformedGitOutput},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseBlobCheck(id, []byte(tt.output)); !errors.Is(err, tt.err) {
				t.Fatalf("parseBlobCheck(%q) error = %v, want %v", tt.output, err, tt.err)
			}
		})
	}
}
