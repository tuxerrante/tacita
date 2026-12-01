package gitlog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testRegularMode    = "100644"
	testExecutableMode = "100755"
)

// TestEachTreeEntryListsTheCommitTree covers one tree holding every entry shape
// at once, read from a worktree and from a bare clone: nested go.mod files, an
// executable, hostile path bytes, a symlink, vendor segments at two depths, a
// gitlink, a vendored gitlink, and a directory that merely starts with
// `vendor`.
func TestEachTreeEntryListsTheCommitTree(t *testing.T) {
	repository := newChangeTestRepository(t)
	hostile := "dir/od\ndd \tname\xff.go"
	module := hashObject(t, repository, "module example.com/m\n")
	nested := hashObject(t, repository, "module example.com/m/nested\n\ngo 1.25\n")
	target := hashObject(t, repository, "go.mod")
	head := headCommit(t, repository)

	for _, staged := range []struct{ mode, id, path string }{
		{testRegularMode, module, "go.mod"},
		{testRegularMode, nested, "nested/mod/go.mod"},
		{testRegularMode, module, hostile},
		{testExecutableMode, nested, "bin/run.sh"},
		{symlinkMode, target, "link.go"},
		{testRegularMode, module, "vendor/x/lib.go"},
		{testRegularMode, module, "a/vendor/go.mod"},
		{testRegularMode, module, "vendored/keep.go"},
		{gitlinkMode, head, "modules/sub"},
		{gitlinkMode, head, "vendor/sub"},
	} {
		stageEntry(t, repository, staged.mode, staged.id, staged.path)
	}
	commitStaged(t, repository)

	bare := filepath.Join(t.TempDir(), "bare tree.git")
	runTestGit(t, "clone", "--quiet", "--bare", repository, bare)

	want := []TreeEntry{
		{Path: "bin/run.sh", Kind: RegularFileEntry, Blob: mustObjectID(t, nested), Size: 37},
		{Path: hostile, Kind: RegularFileEntry, Blob: mustObjectID(t, module), Size: 21},
		{Path: "go.mod", Kind: RegularFileEntry, Blob: mustObjectID(t, module), Size: 21},
		{Path: "link.go", Kind: SymlinkEntry, Blob: mustObjectID(t, target), Size: 6},
		{Path: "nested/mod/go.mod", Kind: RegularFileEntry, Blob: mustObjectID(t, nested), Size: 37},
		{Path: "vendored/keep.go", Kind: RegularFileEntry, Blob: mustObjectID(t, module), Size: 21},
	}

	for name, path := range map[string]string{"worktree": repository, "bare": bare} {
		t.Run(name, func(t *testing.T) {
			var got []TreeEntry
			diagnostics, err := openTestRepository(t, path).
				EachTreeEntry(t.Context(), headCommit(t, repository), func(entry TreeEntry) error {
					got = append(got, entry)
					return nil
				})
			if err != nil {
				t.Fatalf("EachTreeEntry() error = %v", err)
			}

			if len(got) != len(want) {
				t.Fatalf("visited %d entries, want %d: %+v", len(got), len(want), got)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("entry %d = %+v, want %+v", i, got[i], want[i])
				}
			}
			assertDiagnostics(t, diagnostics, map[Exclusion]uint64{
				{Scope: PathScope, Reason: VendorPathReason}:  3,
				{Scope: PathScope, Reason: GitlinkPathReason}: 1,
			})
		})
	}
}

// TestEachTreeEntryReadsTheCommitNotTheWorktree pins the rule the profile lane
// depends on: an edited tracked file and an untracked file are invisible.
func TestEachTreeEntryReadsTheCommitNotTheWorktree(t *testing.T) {
	repository, head := newTestRepository(t)
	committed, err := os.ReadFile(filepath.Join(repository, "tracked.txt"))
	if err != nil {
		t.Fatalf("reading tracked file: %v", err)
	}
	for name, content := range map[string]string{"tracked.txt": "edited", "untracked.go": "package x"} {
		if err := os.WriteFile(filepath.Join(repository, name), []byte(content), 0o600); err != nil {
			t.Fatalf("writing %s: %v", name, err)
		}
	}
	opened := openTestRepository(t, repository)

	var got []TreeEntry
	if _, err := opened.EachTreeEntry(t.Context(), head, func(entry TreeEntry) error {
		got = append(got, entry)
		return nil
	}); err != nil {
		t.Fatalf("EachTreeEntry() error = %v", err)
	}

	if len(got) != 1 || got[0].Path != "tracked.txt" || got[0].Size != uint64(len(committed)) {
		t.Fatalf("entries = %+v, want only the committed tracked.txt of %d bytes", got, len(committed))
	}
	content, err := opened.ReadBlob(t.Context(), got[0].Blob, len(committed))
	if err != nil {
		t.Fatalf("ReadBlob() error = %v", err)
	}
	if string(content) != string(committed) {
		t.Errorf("ReadBlob() = %q, want the committed %q", content, committed)
	}
}

func TestEachTreeEntryAcceptsAnEmptyTree(t *testing.T) {
	repository := newChangeTestRepository(t)

	diagnostics, err := openTestRepository(t, repository).
		EachTreeEntry(t.Context(), headCommit(t, repository), func(entry TreeEntry) error {
			return fmt.Errorf("visited %q in an empty tree", entry.Path)
		})
	if err != nil {
		t.Fatalf("EachTreeEntry() error = %v", err)
	}
	assertDiagnostics(t, diagnostics, nil)
}

// TestEachTreeEntryStopsWhenTheVisitorRefuses covers the early termination a
// caller's budget relies on: the first refusal ends the listing, and the
// refusal itself comes back, even when it happens to be a Git failure that the
// listing would otherwise try to classify.
func TestEachTreeEntryStopsWhenTheVisitorRefuses(t *testing.T) {
	repository := newChangeTestRepository(t)
	commitTree(t, repository, map[string]string{"a.go": "1", "b.go": "2", "c.go": "3"})
	opened := openTestRepository(t, repository)

	for _, refused := range []error{
		errors.New("budget exhausted"),
		&GitError{Operation: "a visitor's own command", Err: errors.New("failed")},
	} {
		visited := 0
		_, err := opened.EachTreeEntry(t.Context(), headCommit(t, repository), func(TreeEntry) error {
			visited++
			return refused
		})

		if err != refused { //nolint:errorlint // the visitor's error must come back unchanged, not merely matching
			t.Fatalf("EachTreeEntry() error = %v, want the visitor's %v", err, refused)
		}
		if visited != 1 {
			t.Errorf("visited %d entries after refusing the first, want 1", visited)
		}
	}
}

// TestEachTreeEntryEnforcesTheOutputLimit pins the byte budget the decoder does
// not bound. One long-format entry for `a.txt` is 67 bytes on the wire.
func TestEachTreeEntryEnforcesTheOutputLimit(t *testing.T) {
	repository := newChangeTestRepository(t)
	commitTree(t, repository, map[string]string{"a.txt": "1"})
	opened := openTestRepository(t, repository)
	head := headCommit(t, repository)
	keep := func(TreeEntry) error { return nil }

	if _, err := opened.eachTreeEntry(t.Context(), head, keep, 67); err != nil {
		t.Fatalf("eachTreeEntry() with a limit of 67 bytes error = %v", err)
	}

	_, err := opened.eachTreeEntry(t.Context(), head, keep, 66)
	if !errors.Is(err, ErrGitOutputLimit) {
		t.Fatalf("eachTreeEntry() with a limit of 66 bytes error = %v, want ErrGitOutputLimit", err)
	}
}

// TestEachTreeEntryReportsIncompleteRepository removes an object the listing
// needs after Open. A missing blob still exits successfully with a `BAD` size
// and a missing subtree fails the command, and both are confirmed through
// machine-readable output rather than stderr text.
func TestEachTreeEntryReportsIncompleteRepository(t *testing.T) {
	tests := map[string]func(t *testing.T, repository string) string{
		"blob": func(t *testing.T, repository string) string {
			return runTestGit(t, "-C", repository, "rev-parse", "HEAD:dir/only.go")
		},
		"subtree": func(t *testing.T, repository string) string {
			return runTestGit(t, "-C", repository, "rev-parse", "HEAD:dir")
		},
	}

	for name, object := range tests {
		t.Run(name, func(t *testing.T) {
			repository := newChangeTestRepository(t)
			commitTree(t, repository, map[string]string{"dir/only.go": "package " + name, "z.go": "1"})
			opened := openTestRepository(t, repository)
			removeObject(t, repository, object(t, repository))

			_, err := opened.EachTreeEntry(t.Context(), headCommit(t, repository),
				func(TreeEntry) error { return nil })

			if !errors.Is(err, ErrIncompleteRepository) {
				t.Fatalf("EachTreeEntry() error = %v, want ErrIncompleteRepository", err)
			}
			if errors.Is(err, ErrGitFailure) {
				t.Fatalf("EachTreeEntry() error = %v, also matches ErrGitFailure", err)
			}
		})
	}
}

func TestEachTreeEntryPreservesUnclassifiableGitFailure(t *testing.T) {
	repository := newChangeTestRepository(t)
	commitTree(t, repository, map[string]string{"a.go": "1"})
	opened := openTestRepository(t, repository)
	head := headCommit(t, repository)

	objects := filepath.Join(repository, gitDirEntry, "objects")
	if err := os.Rename(objects, objects+".unavailable"); err != nil {
		t.Fatalf("making object store unavailable: %v", err)
	}

	_, err := opened.EachTreeEntry(t.Context(), head, func(TreeEntry) error { return nil })

	if !errors.Is(err, ErrGitFailure) {
		t.Fatalf("EachTreeEntry() error = %v, want ErrGitFailure", err)
	}
	if errors.Is(err, ErrIncompleteRepository) {
		t.Fatalf("EachTreeEntry() error = %v, unexpectedly matches ErrIncompleteRepository", err)
	}
}

// TestEachTreeEntryRequiresACommit keeps the listing "at a commit": a complete
// object ID that names a tree or a blob is a Git failure, not a listing.
func TestEachTreeEntryRequiresACommit(t *testing.T) {
	repository := newChangeTestRepository(t)
	commitTree(t, repository, map[string]string{"a.go": "1"})
	opened := openTestRepository(t, repository)

	for _, revision := range []string{"HEAD^{tree}", "HEAD:a.go"} {
		id := runTestGit(t, "-C", repository, "rev-parse", revision)
		_, err := opened.EachTreeEntry(t.Context(), id, func(entry TreeEntry) error {
			return fmt.Errorf("visited %q", entry.Path)
		})

		if !errors.Is(err, ErrGitFailure) {
			t.Errorf("EachTreeEntry(%s) error = %v, want ErrGitFailure", revision, err)
		}
	}
}

func TestEachTreeEntryRejectsUnvalidatedRevision(t *testing.T) {
	repository, _ := newTestRepository(t)
	opened := openTestRepository(t, repository)

	for _, revision := range []string{"", "HEAD", "--all", strings.Repeat("A", 40), strings.Repeat("a", 41)} {
		_, err := opened.EachTreeEntry(t.Context(), revision, func(TreeEntry) error { return nil })
		if !errors.Is(err, ErrInvalidInput) {
			t.Errorf("EachTreeEntry(%q) error = %v, want ErrInvalidInput", revision, err)
		}
	}
}

func TestEachTreeEntryRefusesAnUnopenedRepository(t *testing.T) {
	var repo Repository
	_, err := repo.EachTreeEntry(t.Context(), strings.Repeat("a", 40), func(TreeEntry) error { return nil })
	if !errors.Is(err, errUninitializedRepository) {
		t.Errorf("EachTreeEntry() error = %v, want errUninitializedRepository", err)
	}
}

// TestEachTreeEntryReportsCallerCancellation covers a caller that gave up
// before the listing started and one that gave up while visiting it. Both are
// reported as the cancellation, not as the killed process it produces.
func TestEachTreeEntryReportsCallerCancellation(t *testing.T) {
	repository := newChangeTestRepository(t)
	commitTree(t, repository, map[string]string{"a.go": "1", "b.go": "2"})
	opened := openTestRepository(t, repository)
	head := headCommit(t, repository)

	t.Run("before the listing", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := opened.EachTreeEntry(ctx, head, func(TreeEntry) error { return nil })

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("EachTreeEntry() error = %v, want context.Canceled", err)
		}
	})

	t.Run("while visiting", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		_, err := opened.EachTreeEntry(ctx, head, func(TreeEntry) error {
			cancel()
			return nil
		})

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("EachTreeEntry() error = %v, want context.Canceled", err)
		}
	})
}

// TestTreeDecoder drives the decoder with byte fixtures for the grammar a real
// Git process does not produce on demand.
func TestTreeDecoder(t *testing.T) {
	blob := strings.Repeat("d", sha1HexLength)
	commit := strings.Repeat("c", sha1HexLength)
	record := func(mode string, objectType string, id string, size string, path string) string {
		return fmt.Sprintf("%s %s %s %7s\t%s\x00", mode, objectType, id, size, path)
	}
	regular := func(path string) string { return record(testRegularMode, blobType, blob, "5", path) }
	entry := func(path string, kind TreeEntryKind, size uint64) TreeEntry {
		return TreeEntry{Path: path, Kind: kind, Blob: mustObjectID(t, blob), Size: size}
	}

	tests := []struct {
		name    string
		input   string
		want    []TreeEntry
		vendor  uint64
		gitlink uint64
		err     error
	}{
		{name: "empty tree"},
		{
			name:  "regular file",
			input: regular("go.mod"),
			want:  []TreeEntry{entry("go.mod", RegularFileEntry, 5)},
		},
		{
			name:  "executable file",
			input: record(testExecutableMode, blobType, blob, "0", "run.sh"),
			want:  []TreeEntry{entry("run.sh", RegularFileEntry, 0)},
		},
		{
			name:  "group-writable file from an old repository",
			input: record("100664", blobType, blob, "5", "old.go"),
			want:  []TreeEntry{entry("old.go", RegularFileEntry, 5)},
		},
		{
			name:  "symlink",
			input: record(symlinkMode, blobType, blob, "6", "link.go"),
			want:  []TreeEntry{entry("link.go", SymlinkEntry, 6)},
		},
		{
			name:  "size wider than the padding",
			input: record(testRegularMode, blobType, blob, "18446744073709551615", "huge.bin"),
			want:  []TreeEntry{entry("huge.bin", RegularFileEntry, 18446744073709551615)},
		},
		{
			name:  "path with a tab, a newline, and a non-UTF-8 byte",
			input: regular("a\tb\nc\xff.go") + regular("-leading dash"),
			want: []TreeEntry{
				entry("a\tb\nc\xff.go", RegularFileEntry, 5),
				entry("-leading dash", RegularFileEntry, 5),
			},
		},
		{
			name:    "gitlink",
			input:   record(gitlinkMode, commitType, commit, "-", "modules/sub") + regular("z.go"),
			want:    []TreeEntry{entry("z.go", RegularFileEntry, 5)},
			gitlink: 1,
		},
		{
			name:   "vendor path",
			input:  regular("vendor/x/lib.go") + regular("a/vendor/go.mod") + regular("vendored/keep.go"),
			want:   []TreeEntry{entry("vendored/keep.go", RegularFileEntry, 5)},
			vendor: 2,
		},
		{
			name:   "vendored gitlink counts only as a vendor path",
			input:  record(gitlinkMode, commitType, commit, "-", "vendor/sub"),
			vendor: 1,
		},
		{
			name:  "blob without a readable size",
			input: record(testRegularMode, blobType, blob, unreadableObjectSize, "gone.go"),
			err:   ErrGitFailure,
		},
		{name: "truncated header", input: "100644 blob " + blob, err: errTruncatedStream},
		{name: "truncated path", input: strings.TrimSuffix(regular("go.mod"), "\x00"), err: errTruncatedStream},
		{name: "empty path", input: regular(""), err: ErrMalformedGitOutput},
		{name: "header without a terminator", input: strings.Repeat("1", 8<<10), err: ErrMalformedGitOutput},
		{name: "over-padded size", input: "100644 blob " + blob + strings.Repeat(" ", 8) + "5\tx\x00", err: ErrMalformedGitOutput},
		{name: "unpadded size", input: "100644 blob " + blob + " 5\tx\x00", err: ErrMalformedGitOutput},
		{name: "padded wide size", input: "100644 blob " + blob + "  12345678\tx\x00", err: ErrMalformedGitOutput},
		{name: "non-octal mode", input: record("1006m4", blobType, blob, "5", "x"), err: ErrMalformedGitOutput},
		{name: "short mode", input: record("10064", blobType, blob, "5", "x"), err: ErrMalformedGitOutput},
		{name: "abbreviated object ID", input: record(testRegularMode, blobType, blob[:39], "5", "x"), err: ErrMalformedGitOutput},
		{name: "uppercase object ID", input: record(testRegularMode, blobType, strings.ToUpper(blob), "5", "x"), err: ErrMalformedGitOutput},
		{name: "tree entry", input: record("040000", "tree", blob, "-", "dir"), err: ErrMalformedGitOutput},
		{name: "blob with a gitlink mode", input: record(gitlinkMode, blobType, blob, "5", "x"), err: ErrMalformedGitOutput},
		{name: "commit with a file mode", input: record(testRegularMode, commitType, commit, "-", "x"), err: ErrMalformedGitOutput},
		{name: "gitlink with a size", input: record(gitlinkMode, commitType, commit, "5", "x"), err: ErrMalformedGitOutput},
		{name: "blob without a size", input: record(testRegularMode, blobType, blob, noObjectSize, "x"), err: ErrMalformedGitOutput},
		{name: "size with a leading zero", input: record(testRegularMode, blobType, blob, "05", "x"), err: ErrMalformedGitOutput},
		{name: "signed size", input: record(testRegularMode, blobType, blob, "+5", "x"), err: ErrMalformedGitOutput},
		{name: "size beyond 64 bits", input: record(testRegularMode, blobType, blob, "18446744073709551616", "x"), err: ErrMalformedGitOutput},
		{name: "tab separated fields", input: "100644\tblob " + blob + " 5\tx\x00", err: ErrMalformedGitOutput},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []TreeEntry
			decoder := &treeDecoder{
				visit:       func(entry TreeEntry) error { got = append(got, entry); return nil },
				diagnostics: Diagnostics{},
			}

			err := decoder.decode(strings.NewReader(tt.input))

			if tt.err != nil {
				if !errors.Is(err, tt.err) {
					t.Fatalf("decode() error = %v, want %v", err, tt.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("decode() error = %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("visited %d entries, want %d: %+v", len(got), len(tt.want), got)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Errorf("entry %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
			assertDiagnostics(t, decoder.diagnostics, map[Exclusion]uint64{
				{Scope: PathScope, Reason: VendorPathReason}:  tt.vendor,
				{Scope: PathScope, Reason: GitlinkPathReason}: tt.gitlink,
			})
		})
	}
}

func TestTreeEntryKindString(t *testing.T) {
	tests := map[TreeEntryKind]string{
		RegularFileEntry: "regular-file",
		SymlinkEntry:     "symlink",
		TreeEntryKind(0): "unknown",
	}

	for kind, want := range tests {
		if got := kind.String(); got != want {
			t.Errorf("TreeEntryKind(%d).String() = %q, want %q", kind, got, want)
		}
	}
}

// stageEntry records one index entry without touching the worktree, which keeps
// modes and path bytes a filesystem may not accept.
func stageEntry(t *testing.T, repository string, mode string, id string, path string) {
	t.Helper()

	runTestGit(t, "-C", repository, "update-index", "--add", "--cacheinfo",
		fmt.Sprintf("%s,%s,%s", mode, id, path))
}

func commitStaged(t *testing.T, repository string) {
	t.Helper()

	runTestGit(t, "-C", repository, "-c", "user.name=Tacita Test",
		"-c", "user.email=tacita@example.invalid",
		"commit", "--quiet", "-m", "tree")
}

// FuzzTreeDecoder asserts that every rejection is classified, and that an
// accepted listing accounts for each record exactly once: visited in input
// order as a file or symlink outside every vendor directory, or counted as
// excluded.
func FuzzTreeDecoder(f *testing.F) {
	blob := strings.Repeat("d", sha1HexLength)
	commit := strings.Repeat("c", sha1HexLength)
	record := func(mode string, objectType string, id string, size string, path string) string {
		return fmt.Sprintf("%s %s %s %7s\t%s\x00", mode, objectType, id, size, path)
	}

	f.Add("")
	f.Add(record(testRegularMode, blobType, blob, "5", "go.mod"))
	f.Add(record(testExecutableMode, blobType, blob, "12345678", "bin/run.sh"))
	f.Add(record(symlinkMode, blobType, blob, "6", "link.go"))
	f.Add(record(gitlinkMode, commitType, commit, "-", "modules/sub"))
	f.Add(record(testRegularMode, blobType, blob, "5", "a/vendor/lib.go"))
	f.Add(record(gitlinkMode, commitType, commit, "-", "vendor/sub"))
	f.Add(record(testRegularMode, blobType, blob, "5", "a\tb\nc\xff.go") +
		record(testRegularMode, blobType, blob, "0", "z.go"))
	f.Add(record(testRegularMode, blobType, blob, unreadableObjectSize, "gone.go"))
	f.Add(record(testRegularMode, blobType, blob, "05", "x"))
	f.Add("100644 blob " + blob + " 5\tx\x00")
	f.Add(record("040000", "tree", blob, "-", "dir"))
	f.Add(record(testRegularMode, commitType, commit, "-", "x"))
	f.Add(record(testRegularMode, blobType, blob, "5", ""))
	f.Add("100644 blob " + blob)

	f.Fuzz(func(t *testing.T, input string) {
		var visited []TreeEntry
		decoder := &treeDecoder{
			visit:       func(entry TreeEntry) error { visited = append(visited, entry); return nil },
			diagnostics: Diagnostics{},
		}

		if err := decoder.decode(strings.NewReader(input)); err != nil {
			// A rejection is either a grammar violation or the one repository
			// failure the grammar carries, a blob without a readable size.
			if !errors.Is(err, ErrMalformedGitOutput) && !errors.Is(err, ErrGitFailure) {
				t.Fatalf("rejected input with an unclassified error: %v", err)
			}
			return
		}

		// Neither a header nor a path can hold a NUL, so an accepted stream has
		// exactly one per record.
		excluded := decoder.diagnostics[Exclusion{Scope: PathScope, Reason: VendorPathReason}] +
			decoder.diagnostics[Exclusion{Scope: PathScope, Reason: GitlinkPathReason}]
		if records := uint64(strings.Count(input, "\x00")); uint64(len(visited))+excluded != records {
			t.Fatalf("visited %d and excluded %d of %d records", len(visited), excluded, records)
		}

		remaining := input
		for _, entry := range visited {
			if entry.Kind != RegularFileEntry && entry.Kind != SymlinkEntry {
				t.Fatalf("visited %q with kind %d", entry.Path, entry.Kind)
			}
			if entry.Path == "" || isVendorPath(entry.Path) {
				t.Fatalf("visited ineligible path %q", entry.Path)
			}
			if !isObjectID(entry.Blob[:]) {
				t.Fatalf("visited %q with object ID %q", entry.Path, entry.Blob[:])
			}

			// The size is always preceded by a space, whatever the padding.
			token := fmt.Sprintf(" %d\t%s\x00", entry.Size, entry.Path)
			at := strings.Index(remaining, token)
			if at < 0 {
				t.Fatalf("visited %+v, which the remaining input does not list", entry)
			}
			remaining = remaining[at+len(token):]
		}
	})
}
