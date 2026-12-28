package layergen

import (
	"slices"
	"strings"
	"testing"
)

// Only a high or critical question reaches a person. The finding it came with
// is published either way, and a severe finding never becomes a question.
func TestQuestionReachesAPersonOnlyAtHighRisk(t *testing.T) {
	reg := fixtureRegistry(t)
	const ask = "Should finishing a recording publish its link?"
	tests := []struct {
		name, question, risk, want string
		dropped                    bool
	}{
		{name: "critical", question: ask, risk: "critical", want: ask},
		{name: "high", question: ask, risk: "high", want: ask},
		{name: "moderate", question: ask, risk: "moderate", dropped: true},
		{name: "low", question: ask, risk: "low", dropped: true},
		{name: "minimal", question: ask, risk: "minimal", dropped: true},
		{name: "not rated", question: ask, dropped: true},
		{name: "high risk without a question", risk: "high"},
		{name: "blank question", question: "  ", risk: "critical"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var notes []string
			diag := func(msg string) { notes = append(notes, msg) }
			rev, sec := revCandidate(), secCandidate("e-1")
			rev.HumanQuestion, rev.QuestionRisk = tt.question, tt.risk
			sec.HumanQuestion, sec.QuestionRisk = tt.question, tt.risk

			findings := mapReviewCandidates([]Candidate{rev}, reg, nil, diag)
			concerns := mapSecurityCandidates([]Candidate{sec}, reg, nil, diag)
			if len(findings) != 1 || len(concerns) != 1 {
				t.Fatalf("published %d findings and %d concerns, want 1 and 1", len(findings), len(concerns))
			}
			if findings[0].Question != tt.want || concerns[0].Question != tt.want {
				t.Fatalf("questions = %q and %q, want %q", findings[0].Question, concerns[0].Question, tt.want)
			}
			reported := slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "not shown") })
			if reported != tt.dropped {
				t.Fatalf("drop reported = %v, want %v: %v", reported, tt.dropped, notes)
			}
		})
	}
}

// Findings and concerns land in the hunk they cite, also when the evidence is
// a removed line and the hunk is not the first one.
func TestCandidatesAnchorInsideTheCitedHunk(t *testing.T) {
	reg := buildEvidenceRegistry(BuildReviewContext(`diff --git a/auth.go b/auth.go
--- a/auth.go
+++ b/auth.go
@@ -1,2 +1,2 @@
 package auth
-var a = 1
+var a = 2
@@ -40,3 +40,2 @@ func open() {
 	load()
-	checkOwner()
 	serve()
`, 0))
	for id, want := range map[string]int{"e-1": 1, "e-2": 1, "e-3": 40, "e-4": 40} {
		if got := mapSecurityCandidates([]Candidate{secCandidate(id)}, reg, nil, func(string) {}); got[0].Line != want {
			t.Errorf("concern on %s is at line %d, want %d", id, got[0].Line, want)
		}
	}
	removed := revCandidate()
	removed.PrimaryEvidence, removed.PrimaryLine = "e-4", 0
	if got := mapReviewCandidates([]Candidate{removed}, reg, nil, func(string) {}); got[0].Line != 40 {
		t.Errorf("finding on a removed line is at line %d, want 40", got[0].Line)
	}
}
