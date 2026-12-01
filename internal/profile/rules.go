package profile

import (
	"go/version"
	"slices"
	"strings"
)

const (
	// goVersionFloor is the frozen floor of `go-version-floor`, in Go toolchain
	// name syntax.
	goVersionFloor = "go1.25"
	// maxPackageDepth is the frozen number of counted segments a package
	// directory may sit below its nearest module root.
	maxPackageDepth = 2
	gopkgInPrefix   = "gopkg.in/"
)

var (
	// layoutSegments are the frozen layout directory names `max-package-depth`
	// does not count when one is the first segment below a module root.
	layoutSegments = []string{"internal", "cmd", "pkg"}
	// layerBasenames are the frozen `domain-over-layers` basenames.
	layerBasenames = []string{"service", "repository", "controller", "domain"}
	// genericBasenames are the frozen `no-generic-packages` basenames.
	genericBasenames = []string{"utils", "helpers", "common"}
	// heavyFrameworkPrefixes are the frozen heavy-framework module prefixes.
	heavyFrameworkPrefixes = []string{
		"github.com/onsi/ginkgo",
		"github.com/golang/mock",
		"go.uber.org/mock",
	}
)

// ruleEvidence returns the unsorted evidence of one applicable rule. modules
// are root-sorted with distinct roots and directories are sorted and distinct.
func ruleEvidence(rule Rule, modules []module, directories []string) ([]Evidence, error) {
	switch rule.Identity() {
	case string(TierGoCore) + "/" + ruleModuleTopology:
		return moduleTopology(modules), nil
	case string(TierGoCore) + "/" + ruleGoVersionFloor:
		return goVersionFloorEvidence(modules), nil
	case string(TierGoCore) + "/" + ruleNoLocalReplace:
		return noLocalReplace(modules), nil
	case string(TierGoCore) + "/" + ruleSemanticImportVersion:
		return semanticImportVersion(modules), nil
	case string(TierSpf13Idiomatic) + "/" + ruleMaxPackageDepth:
		return maxPackageDepthEvidence(modules, directories), nil
	case string(TierSpf13Idiomatic) + "/" + ruleDomainOverLayers:
		return matchingBasenames(directories, layerBasenames), nil
	case string(TierSpf13Idiomatic) + "/" + ruleNoGenericPackages:
		return matchingBasenames(directories, genericBasenames), nil
	case string(TierSpf13Idiomatic) + "/" + ruleNoHeavyTestFrameworks:
		return noHeavyTestFrameworks(modules), nil
	default:
		return nil, &UnknownRuleError{Identity: rule.Identity()}
	}
}

// moduleTopology records every module root with its declared module path. The
// commit defines the set the rule preserves, so no fact is a violation.
func moduleTopology(modules []module) []Evidence {
	evidence := make([]Evidence, 0, len(modules))
	for _, module := range modules {
		evidence = append(evidence, Evidence{ModuleRoot: module.root, ModulePath: module.modulePath})
	}
	return evidence
}

// goVersionFloorEvidence records every module root with its `go` directive. A
// module violates the floor when it has no directive or declares a version
// older than the floor.
func goVersionFloorEvidence(modules []module) []Evidence {
	evidence := make([]Evidence, 0, len(modules))
	for _, module := range modules {
		evidence = append(evidence, Evidence{
			ModuleRoot:  module.root,
			GoDirective: module.goDirective,
			Violation:   !meetsGoVersionFloor(module.goDirective),
		})
	}
	return evidence
}

// meetsGoVersionFloor orders a `go` directive against the floor with the Go
// toolchain's own version ordering: `1.25`, `1.25rc1`, and `1.25.0` meet a
// `1.25` floor in ascending order, and `1.24.9` does not. An absent directive,
// or one that ordering does not recognize, sorts below every version.
func meetsGoVersionFloor(directive string) bool {
	return version.Compare("go"+directive, goVersionFloor) >= 0
}

// noLocalReplace records every parsed replacement with its module root. A
// replacement violates the rule when its target has no module version.
func noLocalReplace(modules []module) []Evidence {
	var evidence []Evidence
	for _, module := range modules {
		for _, replacement := range module.replacements {
			evidence = append(evidence, Evidence{
				ModuleRoot:  module.root,
				Replacement: replacement,
				Violation:   replacement.local(),
			})
		}
	}
	return evidence
}

// semanticImportVersion records every module root with its declared module
// path. A path violates the rule when its major-version suffix is malformed.
func semanticImportVersion(modules []module) []Evidence {
	evidence := make([]Evidence, 0, len(modules))
	for _, module := range modules {
		evidence = append(evidence, Evidence{
			ModuleRoot: module.root,
			ModulePath: module.modulePath,
			Violation:  !wellFormedMajorSuffix(module.modulePath),
		})
	}
	return evidence
}

// wellFormedMajorSuffix checks a major-version suffix the way the Go command
// recognizes one. A `gopkg.in/` path ending in `.vN` must carry a decimal N
// without a leading zero, `.v0` included. Any other path has a suffix when its
// final segment is `v` followed by digits and dots; that suffix must be a
// decimal N of at least 2 without a dot or a leading zero. A path without a
// suffix, such as one ending in `v2ray` or `version`, has nothing to check.
func wellFormedMajorSuffix(modulePath string) bool {
	if major, found := gopkgInMajor(modulePath); found {
		return major == "0" || major[0] != '0'
	}

	separator := strings.LastIndexByte(modulePath, pathSeparator)
	if separator < 0 {
		return true
	}
	major, found := strings.CutPrefix(modulePath[separator+1:], "v")
	if !found || major == "" || strings.Trim(major, "0123456789.") != "" {
		return true
	}
	return isDecimal(major) && major[0] != '0' && major != "1"
}

// gopkgInMajor returns the digits of the `.vN` suffix of a `gopkg.in/` path.
// A `gopkg.in/` path without that suffix is checked like any other path.
func gopkgInMajor(modulePath string) (string, bool) {
	name, found := strings.CutPrefix(modulePath, gopkgInPrefix)
	if !found {
		return "", false
	}
	index := strings.LastIndex(name, ".v")
	if index <= 0 {
		return "", false
	}
	major := name[index+len(".v"):]
	return major, isDecimal(major)
}

// isDecimal reports whether s is one or more ASCII digits.
func isDecimal(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// maxPackageDepthEvidence records every package directory whose counted depth
// below its nearest module root exceeds the frozen depth, with that root and
// counted depth. A directory under no module root has no depth and is not
// recorded.
func maxPackageDepthEvidence(modules []module, directories []string) []Evidence {
	roots := make([]string, 0, len(modules))
	for _, module := range modules {
		roots = append(roots, module.root)
	}

	var evidence []Evidence
	for _, directory := range directories {
		root, found := nearestModuleRoot(roots, directory)
		if !found {
			continue
		}
		if depth := countedDepth(root, directory); depth > maxPackageDepth {
			evidence = append(evidence, Evidence{
				Directory:  directory,
				ModuleRoot: root,
				Depth:      depth,
				Violation:  true,
			})
		}
	}
	return evidence
}

// nearestModuleRoot returns the longest root that is the directory itself or
// one of its ancestors, comparing whole path segments. Each root is compared
// once, so the work does not grow with the directory's depth.
func nearestModuleRoot(roots []string, directory string) (string, bool) {
	nearest, found := "", false
	for _, root := range roots {
		if !containsDirectory(root, directory) {
			continue
		}
		// The repository root contains every directory and is the shortest match.
		if !found || nearest == rootDirectory || (root != rootDirectory && len(root) > len(nearest)) {
			nearest, found = root, true
		}
	}
	return nearest, found
}

// containsDirectory reports whether root is directory or one of its ancestors.
func containsDirectory(root, directory string) bool {
	if root == rootDirectory || root == directory {
		return true
	}
	return len(directory) > len(root) && directory[len(root)] == pathSeparator && strings.HasPrefix(directory, root)
}

// depthBelow counts the segments between a directory and the module root that
// contains it.
func depthBelow(root, directory string) int {
	if directory == root {
		return 0
	}
	below := directory
	if root != rootDirectory {
		below = directory[len(root)+1:]
	}
	return strings.Count(below, string(pathSeparator)) + 1
}

// countedDepth is depthBelow without a layout segment directly below the
// module root: `internal/store` counts one segment, and `a/internal/store`
// counts three.
func countedDepth(root, directory string) int {
	depth := depthBelow(root, directory)
	if depth == 0 {
		return 0
	}

	below := directory
	if root != rootDirectory {
		below = directory[len(root)+1:]
	}
	first, _, _ := strings.Cut(below, string(pathSeparator))
	if slices.Contains(layoutSegments, first) {
		depth--
	}
	return depth
}

// matchingBasenames records every package directory whose basename is one of
// the frozen names.
func matchingBasenames(directories, names []string) []Evidence {
	var evidence []Evidence
	for _, directory := range directories {
		if slices.Contains(names, baseName(directory)) {
			evidence = append(evidence, Evidence{Directory: directory, Violation: true})
		}
	}
	return evidence
}

// noHeavyTestFrameworks records every requirement on a frozen heavy-framework
// module with its module root.
func noHeavyTestFrameworks(modules []module) []Evidence {
	var evidence []Evidence
	for _, module := range modules {
		for _, requirement := range module.requirements {
			if heavyFramework(requirement.Path) {
				evidence = append(evidence, Evidence{
					ModuleRoot:  module.root,
					Requirement: requirement,
					Violation:   true,
				})
			}
		}
	}
	return evidence
}

// heavyFramework matches a frozen prefix exactly or followed by `/`.
func heavyFramework(modulePath string) bool {
	for _, prefix := range heavyFrameworkPrefixes {
		if modulePath == prefix || strings.HasPrefix(modulePath, prefix+"/") {
			return true
		}
	}
	return false
}
