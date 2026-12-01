package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// ModuleVersion is one side of a parsed `replace` directive. Version is empty
// when the directive names none.
type ModuleVersion struct {
	Path    string
	Version string
}

// ModuleReplacement is one parsed `replace` directive.
type ModuleReplacement struct {
	Old ModuleVersion
	New ModuleVersion
}

// local reports whether the replacement target has no module version, which is
// the contract's whole definition of a local replacement.
func (r ModuleReplacement) local() bool {
	return r.New.Version == ""
}

// ModuleRequirement is one parsed `require` directive.
type ModuleRequirement struct {
	Path    string
	Version string
}

// goMod holds the fields of one go.mod the rules read. goDirective is empty
// when the file has no `go` directive.
type goMod struct {
	modulePath   string
	goDirective  string
	requirements []ModuleRequirement
	replacements []ModuleReplacement
}

// The types below mirror the `go mod edit -json` schema of the frozen helper
// toolchain. Every documented field is declared so that an undocumented one is
// rejected; fields no rule reads stay undecoded.

type goModJSON struct {
	Module    *modPathJSON
	Go        string
	Toolchain json.RawMessage
	Godebug   json.RawMessage
	Require   []requireJSON
	Exclude   json.RawMessage
	Replace   []replaceJSON
	Retract   json.RawMessage
	Tool      json.RawMessage
	Ignore    json.RawMessage
}

type modPathJSON struct {
	Path       string
	Deprecated json.RawMessage
}

type requireJSON struct {
	Path     string
	Version  string
	Indirect json.RawMessage
}

type moduleJSON struct {
	Path    string
	Version string
}

type replaceJSON struct {
	Old moduleJSON
	New moduleJSON
}

// decodeGoMod decodes one `go mod edit -json` document. Output that is not
// exactly one object of the documented schema is a [HelperOutputError]; a
// document without a module path is a [MalformedGoModError], because the Go
// command accepts a go.mod that declares no module and the profile rules
// cannot use one.
func decodeGoMod(output []byte) (goMod, error) {
	decoder := json.NewDecoder(bytes.NewReader(output))
	decoder.DisallowUnknownFields()

	var document goModJSON
	if err := decoder.Decode(&document); err != nil {
		return goMod{}, &HelperOutputError{Reason: "not the documented go.mod JSON object"}
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return goMod{}, &HelperOutputError{Reason: "data after the go.mod JSON object"}
	}
	if document.Module == nil {
		return goMod{}, &HelperOutputError{Reason: "no Module object"}
	}
	if document.Module.Path == "" {
		return goMod{}, &MalformedGoModError{Reason: "no module path"}
	}

	parsed := goMod{
		modulePath:  document.Module.Path,
		goDirective: document.Go,
	}
	for _, requirement := range document.Require {
		if requirement.Path == "" {
			return goMod{}, &HelperOutputError{Reason: "requirement without a path"}
		}
		parsed.requirements = append(parsed.requirements, ModuleRequirement{
			Path:    requirement.Path,
			Version: requirement.Version,
		})
	}
	for _, replacement := range document.Replace {
		if replacement.Old.Path == "" || replacement.New.Path == "" {
			return goMod{}, &HelperOutputError{Reason: "replacement without a path"}
		}
		parsed.replacements = append(parsed.replacements, ModuleReplacement{
			Old: ModuleVersion(replacement.Old),
			New: ModuleVersion(replacement.New),
		})
	}

	return parsed, nil
}
