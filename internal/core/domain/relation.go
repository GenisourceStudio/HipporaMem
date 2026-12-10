package domain

import (
	"errors"
	"math"
	"fmt"
	"time"
)

type RelationID string

type RelationType string

const (
	RelationSupports RelationType = "supports"
	RelationContradicts RelationType = "contradicts"
	RelationSupersedes RelationType = "supersedes"
	RelationRefines RelationType = "refines"
	RelationDuplicates RelationType = "duplicates"
	RelationDerivedFrom RelationType = "derived_from"
	RelationRelatedTo RelationType = "related_to"
)

type MemoryRelation struct {
	ID RelationID
	From MemoryID
	To MemoryID
	Type RelationType
	Weight float64
	Metadata map[string]string
	CreatedAt time.Time
}

func (r MemoryRelation) Validate() error {
	if r.ID == "" { return errors.New("relation ID is required") }
	if r.From == "" || r.To == "" { return errors.New("relation endpoints are required") }
	if r.From == r.To { return errors.New("self relation is not allowed") }
	switch r.Type {
	case RelationSupports, RelationContradicts, RelationSupersedes, RelationRefines,
		RelationDuplicates, RelationDerivedFrom, RelationRelatedTo:
	default:
		return fmt.Errorf("unsupported relation type %q", r.Type)
	}
	if math.IsNaN(r.Weight) || math.IsInf(r.Weight, 0) || r.Weight < 0 || r.Weight > 1 { return errors.New("relation weight must be within [0,1]") }
	return nil
}
