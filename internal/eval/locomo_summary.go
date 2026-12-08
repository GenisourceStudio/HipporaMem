package eval

import "hippora/internal/app"

// summaryTurnsFromConversation converts a LoCoMo conversation into the app
// layer's summary input. The distillation itself lives in app.SummaryService —
// eval only adapts its own data shape.
func SummaryTurnsFromConversation(c LoCoMoConversation) []app.SummaryTurn {
	var out []app.SummaryTurn
	for _, s := range c.Sessions {
		for _, t := range s.Turns {
			out = append(out, app.SummaryTurn{
				Speaker:     t.Speaker,
				DiaID:       t.DiaID,
				Text:        t.Text,
				SessionDate: s.DateTime,
			})
		}
	}
	return out
}
