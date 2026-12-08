package eval

// LoCoMo dataset loader (docs 18 §4, §5.1).
//
// LoCoMo (Long-term Conversational Memory benchmark, ACL 2024, Snap Research)
// is a JSON file `locomo10.json` whose top level is a 10-element array, one
// element per long conversation. Each element bundles multi-session dialogue,
// QA annotations, event summaries, observations and session summaries. This
// loader covers the QA task only (docs 18 §1): it parses the conversation and
// the QA pairs, and drops the summarization/observation annotations.
//
// Dataset license: CC BY-NC 4.0 (non-commercial). See data/locomo/LICENSE.txt.

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
)

// LoCoMo QA categories, as measured from the released locomo10.json (docs 18
// §4.1). NOTE: some third-party loaders number these differently (e.g. 1 =
// single_hop); always refer to the table below, not to external comments.
const (
	// LoCoMoCatMultiHop integrates facts across multiple sessions.
	LoCoMoCatMultiHop = 1
	// LoCoMoCatTemporal reasons about time-related information.
	LoCoMoCatTemporal = 2
	// LoCoMoCatOpenDomain requires external or commonsense knowledge.
	LoCoMoCatOpenDomain = 3
	// LoCoMoCatSingleHop extracts a fact from a single session.
	LoCoMoCatSingleHop = 4
	// LoCoMoCatAdversarial carries misleading premises and is excluded from
	// evaluation.
	LoCoMoCatAdversarial = 5
)

// LoCoMoCategoryName maps a category id to its human-readable name.
func LoCoMoCategoryName(cat int) string {
	switch cat {
	case LoCoMoCatMultiHop:
		return "multi_hop"
	case LoCoMoCatTemporal:
		return "temporal"
	case LoCoMoCatOpenDomain:
		return "open_domain"
	case LoCoMoCatSingleHop:
		return "single_hop"
	case LoCoMoCatAdversarial:
		return "adversarial"
	default:
		return "unknown"
	}
}

// LoCoMoTurn is a single dialogue turn within a session (docs 18 §4.2).
type LoCoMoTurn struct {
	Speaker string
	DiaID   string
	Text    string
	// ImageCaption is the BLIP caption for a shared image. LoCoMo does not ship
	// the image bytes, but the caption text IS the evidence for a large share of
	// multi-hop and open-domain questions ("a photo of a collection of star wars
	// movies") — dropping it removes the only textual trace of those facts
	// (docs 18 §10.9).
	ImageCaption string
	// HasImage marks a turn that shared an image, even when the caption is empty.
	HasImage bool
}

// LoCoMoSession is one non-empty session within a conversation.
type LoCoMoSession struct {
	Num      int
	DateTime string
	Turns    []LoCoMoTurn
}

// LoCoMoQA is one question-answer annotation (docs 18 §4.1).
type LoCoMoQA struct {
	Question string
	Answer   string // empty for adversarial (category 5) questions
	Evidence []string
	Category int
}

// LoCoMoConversation is one parsed conversation with its QA pairs.
type LoCoMoConversation struct {
	SampleID string
	SpeakerA string
	SpeakerB string
	Sessions []LoCoMoSession
	QA       []LoCoMoQA
}

// DateRange returns "first — last" of the conversation's session timestamps,
// or "" when no session carries a date. Used to anchor relative time
// expressions during judging (docs 18 §5.4).
func (c LoCoMoConversation) DateRange() string {
	first, last := "", ""
	for _, s := range c.Sessions {
		if s.DateTime == "" {
			continue
		}
		if first == "" {
			first = s.DateTime
		}
		last = s.DateTime
	}
	if first == "" {
		return ""
	}
	if first == last {
		return first
	}
	return first + " — " + last
}

// SessionDate returns the date of the session targeted by a dia_id such as
// "D1:3" (session 1), or "" when the dia_id is malformed or unknown. Used to
// anchor relative time expressions ("last week") to real dates when answering
// temporal questions (docs 18 §10.6).
func (c LoCoMoConversation) SessionDate(diaID string) string {
	n, ok := sessionNumFromDiaID(diaID)
	if !ok {
		return ""
	}
	for _, s := range c.Sessions {
		if s.Num == n {
			return s.DateTime
		}
	}
	return ""
}

// sessionNumFromDiaID parses "D<n>:<turn>" into n.
func sessionNumFromDiaID(diaID string) (int, bool) {
	if len(diaID) < 3 || diaID[0] != 'D' {
		return 0, false
	}
	colon := -1
	for i := 1; i < len(diaID); i++ {
		if diaID[i] == ':' {
			colon = i
			break
		}
	}
	if colon < 2 {
		return 0, false
	}
	n := 0
	for _, r := range diaID[1:colon] {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

// rawLoCoMoSample mirrors the JSON shape of one element of locomo10.json.
type rawLoCoMoSample struct {
	SampleID     string                     `json:"sample_id"`
	Conversation map[string]json.RawMessage `json:"conversation"`
	QA           []rawLoCoMoQA              `json:"qa"`
}

type rawLoCoMoQA struct {
	Question string          `json:"question"`
	Answer   json.RawMessage `json:"answer"`
	AdversarialAnswer json.RawMessage `json:"adversarial_answer"`
	Evidence []string        `json:"evidence"`
	Category int             `json:"category"`
}

type rawLoCoMoTurn struct {
	Speaker      string   `json:"speaker"`
	DiaID        string   `json:"dia_id"`
	Text         string   `json:"text"`
	BlipCaption  string   `json:"blip_caption"`
	ImgURL       []string `json:"img_url"`
}

// LoadLoCoMo parses a locomo10.json file into []LoCoMoConversation, skipping
// empty sessions and (by default) dropping adversarial (category 5) QA pairs.
// Set includeAdversarial to retain category 5 questions.
func LoadLoCoMo(path string, includeAdversarial bool) ([]LoCoMoConversation, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	var raw []rawLoCoMoSample
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}

	convs := make([]LoCoMoConversation, 0, len(raw))
	for _, s := range raw {
		c, err := parseSample(s, includeAdversarial)
		if err != nil {
			return nil, fmt.Errorf("sample %q: %w", s.SampleID, err)
		}
		convs = append(convs, c)
	}
	return convs, nil
}

func parseSample(s rawLoCoMoSample, includeAdversarial bool) (LoCoMoConversation, error) {
	c := LoCoMoConversation{
		SampleID: s.SampleID,
		SpeakerA: stringField(s.Conversation, "speaker_a"),
		SpeakerB: stringField(s.Conversation, "speaker_b"),
	}

	// Collect session keys, sorted by session number. A key like
	// "session_1_date_time" must NOT be treated as a session; only keys that
	// match exactly "session_<digits>" are sessions (docs 18 §4.1).
	sessionNums := make([]int, 0)
	for key := range s.Conversation {
		if n, ok := parseSessionNum(key); ok {
			sessionNums = append(sessionNums, n)
		}
	}
	sort.Ints(sessionNums)
	seen := map[int]bool{}
	uniq := sessionNums[:0]
	for _, n := range sessionNums {
		if !seen[n] {
			seen[n] = true
			uniq = append(uniq, n)
		}
	}
	sessionNums = uniq

	for _, n := range sessionNums {
		sessionKey := fmt.Sprintf("session_%d", n)
		rawSess, ok := s.Conversation[sessionKey]
		if !ok {
			continue
		}
		var turns []rawLoCoMoTurn
		if err := json.Unmarshal(rawSess, &turns); err != nil {
			return c, fmt.Errorf("session_%d: %w", n, err)
		}
		// Skip empty sessions (docs 18 §5.1).
		if len(turns) == 0 {
			continue
		}

		sess := LoCoMoSession{
			Num:      n,
			DateTime: stringField(s.Conversation, fmt.Sprintf("session_%d_date_time", n)),
			Turns:    make([]LoCoMoTurn, 0, len(turns)),
		}
		for _, t := range turns {
			sess.Turns = append(sess.Turns, LoCoMoTurn{
				Speaker:      t.Speaker,
				DiaID:        t.DiaID,
				Text:         t.Text,
				ImageCaption: t.BlipCaption,
				HasImage:     t.BlipCaption != "" || len(t.ImgURL) > 0,
			})
		}
		c.Sessions = append(c.Sessions, sess)
	}

	for _, q := range s.QA {
		if !includeAdversarial && q.Category == LoCoMoCatAdversarial {
			continue
		}
		answer := rawToString(q.Answer)
		if answer == "" {
			answer = rawToString(q.AdversarialAnswer)
		}
		c.QA = append(c.QA, LoCoMoQA{
			Question: q.Question,
			Answer:   answer,
			Evidence: q.Evidence,
			Category: q.Category,
		})
	}

	return c, nil
}

// parseSessionNum returns the session number and true when key has the exact
// form "session_<digits>" (e.g. "session_1"), and false otherwise (including
// "session_1_date_time" and "speaker_a").
func parseSessionNum(key string) (int, bool) {
	const prefix = "session_"
	if len(key) <= len(prefix) || key[:len(prefix)] != prefix {
		return 0, false
	}
	rest := key[len(prefix):]
	if rest == "" {
		return 0, false
	}
	n := 0
	for _, r := range rest {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

func stringField(m map[string]json.RawMessage, key string) string {
	raw, ok := m[key]
	if !ok {
		return ""
	}
	return rawToString(raw)
}

// rawToString decodes a JSON value that is either a string or a number into a
// string. LoCoMo answers are mostly strings, but a handful are bare integers
// (e.g. year "2022", count "3"), which must be normalized to strings.
func rawToString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	// Fast path: JSON string.
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	// Fallback: JSON number (or anything else that unmarshals to a value).
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return ""
	}
	return fmt.Sprintf("%v", v)
}
