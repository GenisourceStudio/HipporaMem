package memoryintel

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"hippora/internal/core/domain"
)

var (
	uriSchemeRE    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*$`)
	credentialRE   = regexp.MustCompile(`(?i)(token|api[_-]?key|secret|password|authorization|access[_-]?key)\s*[:=]`)
	jwtRE          = regexp.MustCompile(`(?i)eyj[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]+`)
	windowsDriveRE = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
)

// workspaceMarkers are path fragments that must never appear in a source ref:
// refs are opaque locators, not local filesystem paths.
var workspaceMarkers = []string{
	"/users/", "/home/", "/tmp/", "/private/", "/var/folders/",
	"\\users\\", "c:\\users", "workspace/", "tmp/", "users/", "home/",
}

// ValidateSourceRef checks the MEM-010 trust boundary for one source reference.
// It accepts both URI schemes ("agent://pi/session/abc") and namespace
// locators ("session/123"), and rejects absolute/workspace paths, embedded
// credentials and unlabeled bare strings.
func ValidateSourceRef(ref string) error {
	s := strings.TrimSpace(ref)
	if s == "" {
		return fmt.Errorf("empty source ref")
	}
	if strings.IndexFunc(s, unicode.IsSpace) >= 0 {
		return fmt.Errorf("source ref contains whitespace")
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "\\") || windowsDriveRE.MatchString(s) {
		return fmt.Errorf("source ref leaks an absolute/workspace path")
	}
	lower := strings.ToLower(s)
	for _, marker := range workspaceMarkers {
		if strings.Contains(lower, marker) {
			return fmt.Errorf("source ref leaks a workspace path segment")
		}
	}
	if credentialRE.MatchString(s) || jwtRE.MatchString(s) {
		return fmt.Errorf("source ref leaks a credential token")
	}

	if i := strings.Index(s, "://"); i >= 0 {
		scheme := s[:i]
		if !uriSchemeRE.MatchString(scheme) {
			return fmt.Errorf("invalid source ref scheme %q", scheme)
		}
		if strings.TrimSpace(s[i+3:]) == "" {
			return fmt.Errorf("source ref has no locator after scheme")
		}
		return nil
	}

	// Namespace locator: the first segment is a stable, non-numeric namespace.
	first := s
	if i := strings.IndexAny(s, "/:#"); i >= 0 {
		first = s[:i]
	}
	if first == s || first == "" {
		return fmt.Errorf("source ref requires a scheme or namespace")
	}
	if !uriSchemeRE.MatchString(first) {
		return fmt.Errorf("invalid source ref namespace %q", first)
	}
	return nil
}

// SourceRefIssue is one rejected reference with its machine-readable reason.
type SourceRefIssue struct {
	MemoryID domain.MemoryID `json:"memory_id"`
	Ref      string          `json:"ref"`
	Reason   string          `json:"reason"`
}

// AttributionReport summarizes source coverage for a batch of Memories.
type AttributionReport struct {
	Memories    int              `json:"memories"`
	WithSource  int              `json:"with_source"`
	ValidRefs   int              `json:"valid_refs"`
	InvalidRefs int              `json:"invalid_refs"`
	Coverage    float64          `json:"coverage"` // WithSource / Memories
	Issues      []SourceRefIssue `json:"issues"`
}

// AuditSourceRefs validates every canonical source ref in the batch (using
// Memory.CanonicalSourceRefs, so SourceRef and SourceRefs are both covered)
// and reports coverage plus issues in deterministic input order.
func AuditSourceRefs(memories []domain.Memory) AttributionReport {
	report := AttributionReport{Memories: len(memories), Issues: []SourceRefIssue{}}
	for _, m := range memories {
		refs := m.CanonicalSourceRefs()
		if len(refs) == 0 {
			report.Issues = append(report.Issues, SourceRefIssue{MemoryID: m.ID, Reason: "missing_source_ref"})
			continue
		}
		validForMemory := false
		for _, ref := range refs {
			if err := ValidateSourceRef(ref); err != nil {
				report.InvalidRefs++
				report.Issues = append(report.Issues, SourceRefIssue{MemoryID: m.ID, Ref: ref, Reason: err.Error()})
				continue
			}
			report.ValidRefs++
			validForMemory = true
		}
		if validForMemory {
			report.WithSource++
		}
	}
	if report.Memories > 0 {
		report.Coverage = float64(report.WithSource) / float64(report.Memories)
	}
	return report
}
