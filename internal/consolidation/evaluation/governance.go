package evaluation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type DatasetValidation struct {
	Version string `json:"version"`
	CaseCount int `json:"case_count"`
	ActionCounts map[string]int `json:"action_counts"`
	LabelCounts map[string]int `json:"label_counts"`
	DuplicateDescriptionCount int `json:"duplicate_description_count"`
	Fingerprint string `json:"fingerprint"`
}

type DatasetDiff struct {
	FromVersion string `json:"from_version"`
	ToVersion string `json:"to_version"`
	Added []string `json:"added"`
	Removed []string `json:"removed"`
	Changed []string `json:"changed"`
	Unchanged int `json:"unchanged"`
}

type DatasetSplit struct {
	Seed string `json:"seed"`
	Train Dataset `json:"train"`
	Validation Dataset `json:"validation"`
	Test Dataset `json:"test"`
}

// ValidateDataset performs strict structural and annotation checks without
// modifying the source dataset.
func ValidateDataset(dataset Dataset) (DatasetValidation, error) {
	if strings.TrimSpace(dataset.Version) == "" { return DatasetValidation{}, fmt.Errorf("dataset version is required") }
	if len(dataset.Cases) == 0 { return DatasetValidation{}, fmt.Errorf("dataset must contain at least one case") }
	result := DatasetValidation{Version:dataset.Version,CaseCount:len(dataset.Cases),ActionCounts:map[string]int{},LabelCounts:map[string]int{}}
	seenIDs := map[string]bool{}
	descriptions := map[string]bool{}
	for _, c := range dataset.Cases {
		if err := validateCase(c); err != nil { return DatasetValidation{}, err }
		if seenIDs[c.ID] { return DatasetValidation{}, fmt.Errorf("duplicate case ID %q",c.ID) }
		seenIDs[c.ID] = true
		result.ActionCounts[string(c.ExpectedAction)]++
		desc := strings.ToLower(strings.Join(strings.Fields(c.Description)," "))
		if descriptions[desc] { result.DuplicateDescriptionCount++ }
		descriptions[desc] = true
		labels := map[string]bool{}
		for _, label := range c.Labels {
			label = strings.TrimSpace(label)
			if label == "" { return DatasetValidation{}, fmt.Errorf("case %q contains an empty label",c.ID) }
			if labels[label] { return DatasetValidation{}, fmt.Errorf("case %q contains duplicate label %q",c.ID,label) }
			labels[label] = true
			result.LabelCounts[label]++
		}
	}
	canonical, err := json.Marshal(dataset)
	if err != nil { return DatasetValidation{}, err }
	sum := sha256.Sum256(canonical)
	result.Fingerprint = hex.EncodeToString(sum[:])
	return result,nil
}

// DiffDatasets compares cases by stable ID. A changed case includes any
// change to its expected action, targets, survivor, description, or labels.
func DiffDatasets(from, to Dataset) (DatasetDiff,error) {
	if _,err:=ValidateDataset(from);err!=nil{return DatasetDiff{},fmt.Errorf("from dataset: %w",err)}
	if _,err:=ValidateDataset(to);err!=nil{return DatasetDiff{},fmt.Errorf("to dataset: %w",err)}
	old:=map[string]Case{}; next:=map[string]Case{}
	for _,c:=range from.Cases{old[c.ID]=c}; for _,c:=range to.Cases{next[c.ID]=c}
	d:=DatasetDiff{FromVersion:from.Version,ToVersion:to.Version}
	for id,c:=range old { n,ok:=next[id]; if !ok {d.Removed=append(d.Removed,id);continue}; a,_:=json.Marshal(c);b,_:=json.Marshal(n);if string(a)!=string(b){d.Changed=append(d.Changed,id)}else{d.Unchanged++} }
	for id:=range next {if _,ok:=old[id];!ok{d.Added=append(d.Added,id)}}
	sort.Strings(d.Added);sort.Strings(d.Removed);sort.Strings(d.Changed)
	return d,nil
}

// SplitDataset assigns each case deterministically by SHA-256(seed + case ID).
// Ratios must be non-negative and sum to 1 within a small floating tolerance.
func SplitDataset(dataset Dataset, seed string, trainRatio, validationRatio, testRatio float64) (DatasetSplit,error) {
	if _,err:=ValidateDataset(dataset);err!=nil{return DatasetSplit{},err}
	if strings.TrimSpace(seed)==""{return DatasetSplit{},fmt.Errorf("split seed is required")}
	if trainRatio<0||validationRatio<0||testRatio<0||trainRatio>1||validationRatio>1||testRatio>1||trainRatio+validationRatio+testRatio<0.999999||trainRatio+validationRatio+testRatio>1.000001{return DatasetSplit{},fmt.Errorf("split ratios must be within [0,1] and sum to 1")}
	out:=DatasetSplit{Seed:seed,Train:Dataset{Version:dataset.Version+"-train"},Validation:Dataset{Version:dataset.Version+"-validation"},Test:Dataset{Version:dataset.Version+"-test"}}
	for _,c:=range dataset.Cases {
		sum:=sha256.Sum256([]byte(seed+"\x00"+c.ID))
		value:=float64(uint64(sum[0])<<24|uint64(sum[1])<<16|uint64(sum[2])<<8|uint64(sum[3]))/float64(1<<32)
		switch {case value<trainRatio:out.Train.Cases=append(out.Train.Cases,c);case value<trainRatio+validationRatio:out.Validation.Cases=append(out.Validation.Cases,c);default:out.Test.Cases=append(out.Test.Cases,c)}
	}
	return out,nil
}
