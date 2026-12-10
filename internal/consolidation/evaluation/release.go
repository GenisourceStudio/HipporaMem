package evaluation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const GoldReleaseSchemaVersion = "1"

type DatasetKind string
const (
	DatasetKindSynthetic DatasetKind = "synthetic"
	DatasetKindHumanCurated DatasetKind = "human_curated"
)

type GoldReleaseManifest struct {
	ReleaseID string `json:"release_id"`
	Kind DatasetKind `json:"kind"`
	DatasetVersion string `json:"dataset_version"`
	DatasetFingerprint string `json:"dataset_fingerprint"`
	SourceDatasetVersion string `json:"source_dataset_version"`
	SourceDatasetFingerprint string `json:"source_dataset_fingerprint"`
	AnnotationSetSHA256 string `json:"annotation_set_sha256"`
	AdjudicationSetSHA256 string `json:"adjudication_set_sha256"`
	SchemaVersion string `json:"schema_version"`
	CaseCount int `json:"case_count"`
	ReleasedAt time.Time `json:"released_at"`
	Quality AnnotationReliability `json:"quality"`
}

type GoldRelease struct {
	Dataset Dataset `json:"dataset"`
	Manifest GoldReleaseManifest `json:"manifest"`
}

func BuildGoldRelease(version string, source Dataset, annotations []Annotation, adjudications []Adjudication, releasedAt time.Time) (GoldRelease,error) {
	if releasedAt.IsZero() { return GoldRelease{},fmt.Errorf("release timestamp is required") }
	gold,err:=BuildGoldDataset(version,source,annotations,adjudications); if err!=nil{return GoldRelease{},err}
	sourceValidation,err:=ValidateDataset(source);if err!=nil{return GoldRelease{},err}
	goldValidation,err:=ValidateDataset(gold);if err!=nil{return GoldRelease{},err}
	quality,err:=AnalyzeAnnotationReliability(source,annotations);if err!=nil{return GoldRelease{},err}
	annotationBytes,err:=canonicalAnnotations(annotations);if err!=nil{return GoldRelease{},err}
	adjudicationBytes,err:=canonicalAdjudications(adjudications);if err!=nil{return GoldRelease{},err}
	m:=GoldReleaseManifest{Kind:DatasetKindHumanCurated,DatasetVersion:gold.Version,DatasetFingerprint:goldValidation.Fingerprint,SourceDatasetVersion:source.Version,SourceDatasetFingerprint:sourceValidation.Fingerprint,AnnotationSetSHA256:hashBytes(annotationBytes),AdjudicationSetSHA256:hashBytes(adjudicationBytes),SchemaVersion:GoldReleaseSchemaVersion,CaseCount:len(gold.Cases),ReleasedAt:releasedAt.UTC(),Quality:quality}
	identity:=struct{Kind DatasetKind;Version,Fingerprint,SourceFingerprint,Annotations,Adjudications,Schema string}{m.Kind,m.DatasetVersion,m.DatasetFingerprint,m.SourceDatasetFingerprint,m.AnnotationSetSHA256,m.AdjudicationSetSHA256,m.SchemaVersion}
	raw,_:=json.Marshal(identity);sum:=sha256.Sum256(raw);m.ReleaseID=hex.EncodeToString(sum[:])
	return GoldRelease{Dataset:gold,Manifest:m},nil
}

// VerifyGoldReleaseEvidence verifies the manifest against the original source
// dataset and the exact annotation/adjudication evidence used to build the release.
// VerifyGoldRelease alone checks the packaged dataset and manifest identity;
// this stronger function also validates provenance digests.
func VerifyGoldReleaseEvidence(release GoldRelease, source Dataset, annotations []Annotation, adjudications []Adjudication) error {
	if err := VerifyGoldRelease(release); err != nil { return err }
	sourceValidation, err := ValidateDataset(source)
	if err != nil { return fmt.Errorf("validate source dataset: %w", err) }
	if source.Version != release.Manifest.SourceDatasetVersion || sourceValidation.Fingerprint != release.Manifest.SourceDatasetFingerprint {
		return fmt.Errorf("source dataset does not match release provenance")
	}
	gold, err := BuildGoldDataset(release.Manifest.DatasetVersion, source, annotations, adjudications)
	if err != nil { return fmt.Errorf("rebuild gold dataset from evidence: %w", err) }
	goldValidation, err := ValidateDataset(gold)
	if err != nil { return err }
	if goldValidation.Fingerprint != release.Manifest.DatasetFingerprint {
		return fmt.Errorf("gold dataset does not match annotation evidence")
	}
	annotationBytes, err := canonicalAnnotations(annotations)
	if err != nil { return err }
	adjudicationBytes, err := canonicalAdjudications(adjudications)
	if err != nil { return err }
	if hashBytes(annotationBytes) != release.Manifest.AnnotationSetSHA256 {
		return fmt.Errorf("annotation evidence SHA-256 mismatch")
	}
	if hashBytes(adjudicationBytes) != release.Manifest.AdjudicationSetSHA256 {
		return fmt.Errorf("adjudication evidence SHA-256 mismatch")
	}
	return nil
}

func VerifyGoldRelease(release GoldRelease) error {
	m:=release.Manifest
	if m.Kind!=DatasetKindHumanCurated { return fmt.Errorf("gold release kind must be human_curated") }
	if m.SchemaVersion!=GoldReleaseSchemaVersion { return fmt.Errorf("unsupported release schema version %q",m.SchemaVersion) }
	v,err:=ValidateDataset(release.Dataset);if err!=nil{return err}
	if release.Dataset.Version!=m.DatasetVersion || v.Fingerprint!=m.DatasetFingerprint || len(release.Dataset.Cases)!=m.CaseCount { return fmt.Errorf("release dataset does not match manifest") }
	if strings.TrimSpace(m.ReleaseID)=="" || m.AnnotationSetSHA256=="" || m.AdjudicationSetSHA256=="" || m.ReleasedAt.IsZero() || m.SourceDatasetVersion=="" || m.SourceDatasetFingerprint=="" { return fmt.Errorf("release manifest is incomplete") }
	identity:=struct{Kind DatasetKind;Version,Fingerprint,SourceFingerprint,Annotations,Adjudications,Schema string}{m.Kind,m.DatasetVersion,m.DatasetFingerprint,m.SourceDatasetFingerprint,m.AnnotationSetSHA256,m.AdjudicationSetSHA256,m.SchemaVersion}
	raw,_:=json.Marshal(identity);sum:=sha256.Sum256(raw)
	if hex.EncodeToString(sum[:])!=m.ReleaseID { return fmt.Errorf("release ID does not match manifest content identity") }
	return nil
}

func WriteGoldRelease(directory string, release GoldRelease) error {
	if err:=VerifyGoldRelease(release);err!=nil{return err}
	parent := filepath.Dir(directory)
	if err := os.MkdirAll(parent, 0755); err != nil { return err }
	if err := os.Mkdir(directory, 0755); err != nil { return fmt.Errorf("create immutable release directory: %w", err) }
	created := true
	defer func() { if created { _ = os.RemoveAll(directory) } }()
	datasetBytes,err:=json.MarshalIndent(release.Dataset,"","  ");if err!=nil{return err}
	manifestBytes,err:=json.MarshalIndent(release.Manifest,"","  ");if err!=nil{return err}
	if err:=writeFileAtomic(directory+"/dataset.json",datasetBytes,0444);err!=nil{return err}
	if err:=writeFileAtomic(directory+"/manifest.json",manifestBytes,0444);err!=nil{return err}
	created = false
	return nil
}

func canonicalAnnotations(items []Annotation) ([]byte,error) {
	cp:=append([]Annotation(nil),items...)
	sort.Slice(cp,func(i,j int)bool{if cp[i].CaseID==cp[j].CaseID{return cp[i].AnnotatorID<cp[j].AnnotatorID};return cp[i].CaseID<cp[j].CaseID})
	return MarshalAnnotations(cp)
}
func canonicalAdjudications(items []Adjudication) ([]byte,error) {
	cp:=append([]Adjudication(nil),items...)
	sort.Slice(cp,func(i,j int)bool{return cp[i].CaseID<cp[j].CaseID})
	return json.Marshal(cp)
}
