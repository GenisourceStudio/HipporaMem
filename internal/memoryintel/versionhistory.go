package memoryintel

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/extensions/versioning"
)

// SnapshotSource is the narrow read seam a Core-facing reader needs. The
// versioning extension's *versioning.Store satisfies it; Core never depends on
// extension storage tables or on a concrete constructor.
type SnapshotSource interface {
	History(context.Context, domain.MemoryID) ([]versioning.Snapshot, error)
	Latest(context.Context, domain.MemoryID) (versioning.Snapshot, bool, error)
}

// HistoryReader exposes the extension's append-only history in a Core-safe
// form. It returns defensive copies and can describe before/after versions and
// a rollback plan without writing to Core storage or to the extension store.
type HistoryReader struct {
	source SnapshotSource
}

func NewHistoryReader(source SnapshotSource) (*HistoryReader, error) {
	if source == nil {
		return nil, errors.New("snapshot source is required for version history reading")
	}
	return &HistoryReader{source: source}, nil
}

// Read returns the full history oldest-first.
func (r *HistoryReader) Read(ctx context.Context, id domain.MemoryID) ([]versioning.Snapshot, error) {
	if r == nil || r.source == nil {
		return nil, errors.New("version history reader is not configured")
	}
	snapshots, err := r.source.History(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("read version history: %w", err)
	}
	out := make([]versioning.Snapshot, 0, len(snapshots))
	for _, s := range snapshots {
		out = append(out, cloneSnapshot(s))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// BeforeAfter holds the requested snapshot and its immediate predecessor, if
// one exists. It is the review view for "before/after versions".
type BeforeAfter struct {
	Before *versioning.Snapshot `json:"before,omitempty"`
	After  versioning.Snapshot  `json:"after"`
}

// BeforeAfter locates one version and its predecessor. found is false when
// the version does not exist; a predecessor is optional (version 1).
func (r *HistoryReader) BeforeAfter(ctx context.Context, id domain.MemoryID, version int) (BeforeAfter, bool, error) {
	history, err := r.Read(ctx, id)
	if err != nil {
		return BeforeAfter{}, false, err
	}
	for i, s := range history {
		if s.Version != version {
			continue
		}
		out := BeforeAfter{After: cloneSnapshot(s)}
		if i > 0 {
			before := cloneSnapshot(history[i-1])
			out.Before = &before
		}
		return out, true, nil
	}
	return BeforeAfter{}, false, nil
}

// RollbackPlan is an append-only plan: it describes the next immutable
// snapshot that would restore an earlier version, and is inert until a caller
// explicitly appends it to the versioning store. No Core table is involved.
type RollbackPlan struct {
	MemoryID        domain.MemoryID     `json:"memory_id"`
	RestoresVersion int                 `json:"restores_version"`
	Snapshot        versioning.Snapshot `json:"snapshot"`
}

func (r *HistoryReader) RollbackPlan(ctx context.Context, id domain.MemoryID, version int, note string) (RollbackPlan, error) {
	history, err := r.Read(ctx, id)
	if err != nil {
		return RollbackPlan{}, err
	}
	latest := 0
	for _, s := range history {
		if s.Version > latest {
			latest = s.Version
		}
	}
	var target *versioning.Snapshot
	for i := range history {
		if history[i].Version == version {
			target = &history[i]
			break
		}
	}
	if target == nil {
		return RollbackPlan{}, fmt.Errorf("version %d not found for memory %q", version, id)
	}
	next := latest + 1
	snap := cloneSnapshot(*target)
	snap.ID = fmt.Sprintf("%s:v%d:rollback-from-v%d", id, next, version)
	snap.Version = next
	snap.RecordedAt = time.Now().UTC()
	note = strings.TrimSpace(note)
	if note == "" {
		note = "explicit rollback"
	}
	snap.ChangeNote = fmt.Sprintf("rollback to v%d: %s", version, note)
	if err := snap.Validate(); err != nil {
		return RollbackPlan{}, fmt.Errorf("invalid rollback snapshot: %w", err)
	}
	return RollbackPlan{MemoryID: id, RestoresVersion: version, Snapshot: snap}, nil
}

// SnapshotDiff lists coarse provenance labels for a version transition. It
// never includes raw content values.
type SnapshotDiff struct {
	FromVersion int      `json:"from_version"`
	ToVersion   int      `json:"to_version"`
	Changes     []string `json:"changes"`
}

func DiffSnapshots(before, after versioning.Snapshot) SnapshotDiff {
	d := SnapshotDiff{FromVersion: before.Version, ToVersion: after.Version, Changes: []string{}}
	if before.Type != after.Type {
		d.Changes = append(d.Changes, "type_changed")
	}
	if before.Content != after.Content {
		d.Changes = append(d.Changes, "content_changed")
	}
	if before.Importance != after.Importance {
		d.Changes = append(d.Changes, "importance_changed")
	}
	if before.Confidence != after.Confidence {
		d.Changes = append(d.Changes, "confidence_changed")
	}
	if !equalStrings(before.Tags, after.Tags) {
		d.Changes = append(d.Changes, "tags_changed")
	}
	if !equalStrings(before.Entities, after.Entities) {
		d.Changes = append(d.Changes, "entities_changed")
	}
	if !equalMap(before.Metadata, after.Metadata) {
		d.Changes = append(d.Changes, "metadata_changed")
	}
	if before.SourceRef != after.SourceRef {
		d.Changes = append(d.Changes, "source_ref_changed")
	}
	return d
}

func cloneSnapshot(s versioning.Snapshot) versioning.Snapshot {
	s.Tags = append([]string(nil), s.Tags...)
	s.Entities = append([]string(nil), s.Entities...)
	if s.Metadata != nil {
		meta := make(map[string]string, len(s.Metadata))
		for k, v := range s.Metadata {
			meta[k] = v
		}
		s.Metadata = meta
	}
	return s
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
