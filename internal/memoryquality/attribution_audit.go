package memoryquality

import (
	"hippora/internal/core/domain"
	"hippora/internal/memoryintel"
)

// AuditSourceAttribution runs the MEM-010 batch audit and returns the same
// report used by offline evaluation, so results are reproducible.
func AuditSourceAttribution(memories []domain.Memory) memoryintel.AttributionReport {
	return memoryintel.AuditSourceRefs(memories)
}

// AttributionCoverageScore turns a batch audit into a 0..1 dimension score.
// Coverage is the base; leaked/invalid refs are penalized by up to 30% of the
// covered share so a batch cannot score well by having many broken refs.
func AttributionCoverageScore(report memoryintel.AttributionReport) float64 {
	if report.Memories == 0 {
		return 0
	}
	score := report.Coverage
	if report.InvalidRefs > 0 {
		total := report.ValidRefs + report.InvalidRefs
		if total == 0 {
			return 0
		}
		penalty := float64(report.InvalidRefs) / float64(total) * 0.3
		score *= 1 - penalty
	}
	if score < 0 {
		return 0
	}
	if score > 1 {
		return 1
	}
	return score
}
