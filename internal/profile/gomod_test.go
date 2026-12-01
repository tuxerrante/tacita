package profile

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const completeGoModJSON = `{
	"Module": {"Path": "example.com/app/v2", "Deprecated": "use v3"},
	"Go": "1.25.0",
	"Toolchain": "go1.27.0",
	"Godebug": [{"Key": "panicnil", "Value": "1"}],
	"Require": [
		{"Path": "example.com/lib", "Version": "v1.2.3"},
		{"Path": "github.com/onsi/ginkgo/v2", "Version": "v2.1.0", "Indirect": true}
	],
	"Exclude": [{"Path": "example.com/bad", "Version": "v0.1.0"}],
	"Replace": [
		{"Old": {"Path": "example.com/a"}, "New": {"Path": "../a"}},
		{"Old": {"Path": "example.com/b", "Version": "v1.0.0"}, "New": {"Path": "example.com/c", "Version": "v1.2.0"}}
	],
	"Retract": [{"Low": "v2.0.0", "High": "v2.0.0", "Rationale": "broken"}],
	"Tool": [{"Path": "example.com/tool"}],
	"Ignore": [{"Path": "./node_modules"}]
}`

func TestDecodeGoMod(t *testing.T) {
	t.Run("every documented field", func(t *testing.T) {
		got, err := decodeGoMod([]byte(completeGoModJSON))
		if err != nil {
			t.Fatalf("decodeGoMod() error = %v", err)
		}

		want := goMod{
			modulePath:  "example.com/app/v2",
			goDirective: "1.25.0",
			requirements: []ModuleRequirement{
				{Path: "example.com/lib", Version: "v1.2.3"},
				{Path: "github.com/onsi/ginkgo/v2", Version: "v2.1.0"},
			},
			replacements: []ModuleReplacement{
				{Old: ModuleVersion{Path: "example.com/a"}, New: ModuleVersion{Path: "../a"}},
				{
					Old: ModuleVersion{Path: "example.com/b", Version: "v1.0.0"},
					New: ModuleVersion{Path: "example.com/c", Version: "v1.2.0"},
				},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("decodeGoMod() = %+v, want %+v", got, want)
		}
		if !got.replacements[0].local() || got.replacements[1].local() {
			t.Errorf("local() = %t, %t, want true, false", got.replacements[0].local(), got.replacements[1].local())
		}
	})

	t.Run("minimal", func(t *testing.T) {
		got, err := decodeGoMod([]byte("{\n\t\"Module\": {\n\t\t\"Path\": \"m\"\n\t}\n}\n"))
		if err != nil {
			t.Fatalf("decodeGoMod() error = %v", err)
		}
		if !reflect.DeepEqual(got, goMod{modulePath: "m"}) {
			t.Errorf("decodeGoMod() = %+v, want only a module path", got)
		}
	})

	rejections := []struct {
		name   string
		output string
		want   error
	}{
		{"empty output", "", ErrUnexpectedHelperOutput},
		{"not JSON", "go: errors parsing go.mod", ErrUnexpectedHelperOutput},
		{"array", `[{"Module":{"Path":"m"}}]`, ErrUnexpectedHelperOutput},
		{"null", `null`, ErrUnexpectedHelperOutput},
		{"no Module", `{"Go":"1.25"}`, ErrUnexpectedHelperOutput},
		{"unknown top-level field", `{"Module":{"Path":"m"},"Workspace":true}`, ErrUnexpectedHelperOutput},
		{"unknown module field", `{"Module":{"Path":"m","Version":"v1.0.0"}}`, ErrUnexpectedHelperOutput},
		{"unknown requirement field", `{"Module":{"Path":"m"},"Require":[{"Path":"a","Version":"v1.0.0","Sum":"h1:"}]}`, ErrUnexpectedHelperOutput},
		{"unknown replacement field", `{"Module":{"Path":"m"},"Replace":[{"Old":{"Path":"a"},"New":{"Path":"b"},"Dir":"x"}]}`, ErrUnexpectedHelperOutput},
		{"unknown replacement side field", `{"Module":{"Path":"m"},"Replace":[{"Old":{"Path":"a","Dir":"x"},"New":{"Path":"b"}}]}`, ErrUnexpectedHelperOutput},
		{"Go is not a string", `{"Module":{"Path":"m"},"Go":1.25}`, ErrUnexpectedHelperOutput},
		{"Require is not an array", `{"Module":{"Path":"m"},"Require":{"Path":"a"}}`, ErrUnexpectedHelperOutput},
		{"requirement without a path", `{"Module":{"Path":"m"},"Require":[{"Version":"v1.0.0"}]}`, ErrUnexpectedHelperOutput},
		{"replacement without an old path", `{"Module":{"Path":"m"},"Replace":[{"Old":{},"New":{"Path":"b"}}]}`, ErrUnexpectedHelperOutput},
		{"replacement without a new path", `{"Module":{"Path":"m"},"Replace":[{"Old":{"Path":"a"},"New":{}}]}`, ErrUnexpectedHelperOutput},
		{"second document", `{"Module":{"Path":"m"}}{"Module":{"Path":"n"}}`, ErrUnexpectedHelperOutput},
		{"trailing text", `{"Module":{"Path":"m"}} done`, ErrUnexpectedHelperOutput},
		{"truncated", `{"Module":{"Path":"m"}`, ErrUnexpectedHelperOutput},
		{"empty module path", `{"Module":{"Path":""},"Go":"1.25"}`, ErrMalformedGoMod},
	}
	for _, tt := range rejections {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeGoMod([]byte(tt.output))
			if !errors.Is(err, tt.want) {
				t.Fatalf("decodeGoMod() = %+v, %v, want %v", got, err, tt.want)
			}
			if !reflect.DeepEqual(got, goMod{}) {
				t.Errorf("decodeGoMod() returned %+v alongside an error", got)
			}
		})
	}
}

// goModDocument renders the canonical helper document of a decoded value.
func goModDocument(t *testing.T, parsed goMod) []byte {
	t.Helper()

	document := goModJSON{Module: &modPathJSON{Path: parsed.modulePath}, Go: parsed.goDirective}
	for _, requirement := range parsed.requirements {
		document.Require = append(document.Require, requireJSON{Path: requirement.Path, Version: requirement.Version})
	}
	for _, replacement := range parsed.replacements {
		document.Replace = append(document.Replace, replaceJSON{
			Old: moduleJSON(replacement.Old),
			New: moduleJSON(replacement.New),
		})
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("encoding a decoded go.mod: %v", err)
	}
	return encoded
}

// FuzzDecodeGoMod asserts what the rules rely on: a rejection is always one of
// the two typed outcomes, and an accepted document is a single JSON object of
// documented fields whose decoded value has a module path, complete
// requirement and replacement paths, and survives a canonical round trip.
func FuzzDecodeGoMod(f *testing.F) {
	for _, seed := range []string{
		completeGoModJSON,
		`{"Module":{"Path":"m"}}`,
		`{"Module":{"Path":""}}`,
		`{"Go":"1.25"}`,
		`null`,
		`[]`,
		`{"Module":{"Path":"m"},"Workspace":true}`,
		`{"Module":{"Path":"m","Version":"v1.0.0"}}`,
		`{"Module":{"Path":"m"},"Require":[{"Version":"v1.0.0"}]}`,
		`{"Module":{"Path":"m"},"Require":[{"Path":"a","Sum":"h1:"}]}`,
		`{"Module":{"Path":"m"},"Replace":[{"Old":{},"New":{"Path":"b"}}]}`,
		`{"Module":{"Path":"m"},"Replace":[{"Old":{"Path":"a"},"New":{}}]}`,
		`{"Module":{"Path":"m"},"Replace":[{"Old":{"Path":"a","Dir":"x"},"New":{"Path":"b"}}]}`,
		`{"Module":{"Path":"m"}}{"Module":{"Path":"n"}}`,
		`{"Module":{"Path":"m"}} done`,
		`{"Module":{"Path":"m"}`,
		"{\"Module\":{\"Path\":\"a\xffb\"},\"Go\":\"1.25rc1\"}",
		`{"Module":{"Path":"m"},"Go":1.25}`,
	} {
		f.Add([]byte(seed))
	}

	documented := []string{
		"module", "go", "toolchain", "godebug", "require", "exclude", "replace", "retract", "tool", "ignore",
	}

	f.Fuzz(func(t *testing.T, output []byte) {
		parsed, err := decodeGoMod(output)
		if err != nil {
			if !errors.Is(err, ErrUnexpectedHelperOutput) && !errors.Is(err, ErrMalformedGoMod) {
				t.Fatalf("rejected output with an unclassified error: %v", err)
			}
			if !reflect.DeepEqual(parsed, goMod{}) {
				t.Fatalf("returned %+v alongside an error", parsed)
			}
			return
		}

		var object map[string]json.RawMessage
		if err := json.Unmarshal(output, &object); err != nil {
			t.Fatalf("accepted output that is not one JSON object: %v", err)
		}
		for key := range object {
			if !slices.Contains(documented, strings.ToLower(key)) {
				t.Fatalf("accepted undocumented field %q", key)
			}
		}

		if parsed.modulePath == "" {
			t.Fatal("accepted a go.mod without a module path")
		}
		for _, requirement := range parsed.requirements {
			if requirement.Path == "" {
				t.Fatal("accepted a requirement without a path")
			}
		}
		for _, replacement := range parsed.replacements {
			if replacement.Old.Path == "" || replacement.New.Path == "" {
				t.Fatal("accepted a replacement without a path")
			}
		}

		again, err := decodeGoMod(goModDocument(t, parsed))
		if err != nil {
			t.Fatalf("canonical form of an accepted document was rejected: %v", err)
		}
		if !reflect.DeepEqual(again, parsed) {
			t.Fatalf("canonical round trip changed the value:\n%+v\n%+v", parsed, again)
		}
	})
}

// FuzzNearestModuleRoot checks the segment-prefix walk against a direct
// definition: the longest root that equals the directory or precedes it at a
// separator, with `.` containing everything.
func FuzzNearestModuleRoot(f *testing.F) {
	f.Add("a/b/c", "a\na/b\nab")
	f.Add("abc", "a\nab")
	f.Add("a/bc", "a/b\n.")
	f.Add(".", ".")
	f.Add("x y/\xff", "x y")
	f.Add("b/d", "a\nb/c")
	f.Add("a", "")

	f.Fuzz(func(t *testing.T, directory, rootList string) {
		valid := func(path string) bool {
			return path == rootDirectory || validatePath("fuzz path", path) == nil
		}
		if !valid(directory) {
			t.Skip()
		}
		var roots []string
		for root := range strings.SplitSeq(rootList, "\n") {
			if root == "" {
				continue
			}
			if !valid(root) {
				t.Skip()
			}
			roots = append(roots, root)
		}
		slices.Sort(roots)
		roots = slices.Compact(roots)

		segments := func(path string) int {
			if path == rootDirectory {
				return 0
			}
			return strings.Count(path, "/") + 1
		}
		wantRoot, wantFound := "", false
		for _, root := range roots {
			contains := root == rootDirectory || root == directory || strings.HasPrefix(directory, root+"/")
			if directory == rootDirectory && root != rootDirectory {
				contains = false
			}
			if contains && (!wantFound || segments(root) > segments(wantRoot)) {
				wantRoot, wantFound = root, true
			}
		}

		gotRoot, gotFound := nearestModuleRoot(roots, directory)
		if gotRoot != wantRoot || gotFound != wantFound {
			t.Fatalf("nearestModuleRoot(%q, %q) = %q, %t, want %q, %t", roots, directory, gotRoot, gotFound, wantRoot, wantFound)
		}
		if gotFound {
			if got, want := depthBelow(gotRoot, directory), segments(directory)-segments(gotRoot); got != want {
				t.Fatalf("depthBelow(%q, %q) = %d, want %d", gotRoot, directory, got, want)
			}
		}
	})
}
