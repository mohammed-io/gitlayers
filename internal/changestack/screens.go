package changestack

import "slices"

// Screens is a low-fi drawing of the UX flow a layer changes.
type Screens struct {
	Screens []Screen      `json:"screens"`
	Arrows  []ScreenArrow `json:"arrows"`
}

// Screen is one view, as rows of items from top to bottom.
type Screen struct {
	Title string `json:"title"`
	// Note says in one sentence what a person can now do here.
	Note string         `json:"note,omitempty"`
	Rows [][]ScreenItem `json:"rows"`
}

// ScreenItem is one thing on a screen. File, Line and Unverified are filled by
// the server when the layer is read, never by the model.
type ScreenItem struct {
	Kind        string `json:"kind"`
	Label       string `json:"label"`
	Placeholder bool   `json:"placeholder,omitempty"`
	// New marks what this change added or altered.
	New        bool   `json:"new,omitempty"`
	File       string `json:"file,omitempty"`
	Line       int    `json:"line,omitempty"`
	Unverified bool   `json:"unverified,omitempty"`
}

// ScreenArrow is an action that moves between two screens.
type ScreenArrow struct {
	From int `json:"from"`
	To   int `json:"to"`
	// On is the label of the item on the From screen that the person uses.
	On    string `json:"on,omitempty"`
	Label string `json:"label"`
}

const maxScreens = 3

var screenKinds = []string{"button", "round", "input", "text", "heading", "block", "progress"}

// Clean bounds a model's drawing: at most 3 screens, known kinds, arrows that
// join two of them. It returns nil when nothing is left to draw. A drawing is
// an extra, so bad parts are dropped instead of failing the whole reply.
func (s *Screens) Clean() *Screens {
	if s == nil || len(s.Screens) == 0 {
		return nil
	}
	out := &Screens{Screens: s.Screens[:min(len(s.Screens), maxScreens)]}
	for _, screen := range out.Screens {
		for r, row := range screen.Rows {
			row = slices.DeleteFunc(row, func(i ScreenItem) bool { return !slices.Contains(screenKinds, i.Kind) })
			for i := range row {
				row[i].File, row[i].Line, row[i].Unverified = "", 0, false
			}
			screen.Rows[r] = row
		}
	}
	// Arrows only move forward: the way back explains nothing.
	out.Arrows = slices.DeleteFunc(slices.Clone(s.Arrows), func(a ScreenArrow) bool {
		return a.From < 0 || a.From >= a.To || a.To >= len(out.Screens)
	})
	return out
}
