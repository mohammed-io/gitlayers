package layergen

// Schema v2: the model returns small candidates anchored to Go-issued
// evidence IDs — never paths, line numbers, layer IDs, or graph data. Go
// validates every reference against the trusted manifest, applies policy
// filters, assigns IDs/layers/labels, and maps candidates into the public
// artifact shapes. Invalid candidates are dropped with a diagnostic and
// never partially repaired.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/mohammed-io/letsreview/internal/changestack"
)

// Candidate is the model's complete v2 output unit.
type Candidate struct {
	Kind               string   `json:"kind"`       // security|correctness|performance|simplification
	Severity           string   `json:"severity"`   // critical|major|minor|trivial
	Confidence         string   `json:"confidence"` // high|medium
	Title              string   `json:"title"`
	Detail             string   `json:"detail"`
	PrimaryLine        int      `json:"primaryLine,omitempty"` // verified new-side line within primary evidence
	PrimaryEvidence    string   `json:"primaryEvidence"`       // e-N from the manifest
	SupportingEvidence []string `json:"supportingEvidence,omitempty"`
	Preconditions      []string `json:"preconditions,omitempty"`
	Remediation        string   `json:"remediation,omitempty"`
	Verification       string   `json:"verification,omitempty"`
	// HumanQuestion is set only when the diff cannot settle the matter and a
	// person has to decide. A plain defect leaves it empty.
	HumanQuestion string `json:"humanQuestion,omitempty"`
	// QuestionRisk rates the harm of answering HumanQuestion wrongly:
	// minimal|low|moderate|high|critical. Only high and critical questions
	// reach a person (see askedQuestion).
	QuestionRisk string `json:"questionRisk,omitempty"`
}

type candidatesEnvelope struct {
	SchemaVersion int         `json:"schemaVersion"`
	Candidates    []Candidate `json:"candidates"`
	// Empty is the model's explicit "nothing qualifies" marker. An
	// unmarked empty array means the model did not actually answer —
	// decode fails loudly instead of producing a silent-empty pass.
	Empty bool `json:"empty,omitempty"`
}

// DecodeCandidates strictly decodes a v2 response: schema version 2 only,
// unknown fields rejected, full input consumed. An empty candidates array
// must carry the explicit "empty": true marker — QALAMIO-53 traced a run
// where every pass reported done with empty artifacts to models returning
// bare empty arrays.
func DecodeCandidates(raw []byte) ([]Candidate, error) {
	var env candidatesEnvelope
	if err := decodeStrict(raw, &env); err != nil {
		return nil, err
	}
	if env.SchemaVersion != 2 {
		return nil, fmt.Errorf("unsupported schemaVersion %d (want 2)", env.SchemaVersion)
	}
	if len(env.Candidates) == 0 && !env.Empty {
		return nil, fmt.Errorf(
			`candidates array is empty without the "empty": true marker — set top-level "empty": true when the diff genuinely has no findings`)
	}
	if len(env.Candidates) > maxFindings {
		return nil, fmt.Errorf("%d candidates exceeds bound %d", len(env.Candidates), maxFindings)
	}
	return env.Candidates, nil
}

// evidenceRegistry indexes the manifest's evidence IDs for resolution.
type evidenceRegistry struct {
	byID map[string]EvidenceRef
	file map[string]ContextFile // by evidence ID
}

func buildEvidenceRegistry(rc *ReviewContext) *evidenceRegistry {
	reg := &evidenceRegistry{byID: map[string]EvidenceRef{}, file: map[string]ContextFile{}}
	for _, f := range rc.Files {
		for _, ev := range f.Evidence {
			reg.byID[ev.ID] = ev
			reg.file[ev.ID] = f
		}
	}
	return reg
}

var passKinds = map[string][]string{
	"security": {"security"},
	"review":   {"correctness", "performance", "simplification"},
}

// ValidateCandidatesForPass enforces the v2 contract for one pass: known
// enums, unique candidate identities, evidence IDs that exist in the
// registry, kind matching the pass, and bounded secret-free text. Medium
// confidence is accepted and published like high.
func ValidateCandidatesForPass(pass string, cands []Candidate, reg *evidenceRegistry) ([]Candidate, error) {
	allowed := passKinds[pass]
	if allowed == nil {
		return nil, fmt.Errorf("unknown pass %q", pass)
	}
	seen := map[string]bool{}
	kept := make([]Candidate, 0, len(cands))
	for i, c := range cands {
		label := fmt.Sprintf("candidate %d (%s)", i+1, c.Title)
		if c.Title == "" || c.Detail == "" {
			return nil, fmt.Errorf("%s: title and detail are required", label)
		}
		if !enumIn(c.Kind, allowed...) {
			return nil, fmt.Errorf("%s: kind %q not allowed on the %s pass", label, c.Kind, pass)
		}
		if !enumIn(c.Severity, "critical", "major", "minor", "trivial") {
			return nil, fmt.Errorf("%s: unknown severity %q", label, c.Severity)
		}
		if !enumIn(c.Confidence, "high", "medium") {
			return nil, fmt.Errorf("%s: unsupported confidence %q", label, c.Confidence)
		}
		if _, ok := reg.byID[c.PrimaryEvidence]; !ok {
			return nil, fmt.Errorf("%s: forged evidence id %q", label, c.PrimaryEvidence)
		}
		if c.PrimaryLine != 0 {
			ev := reg.byID[c.PrimaryEvidence]
			file := reg.file[c.PrimaryEvidence]
			if ev.Side != "new" || c.PrimaryLine < ev.Start || c.PrimaryLine > ev.End || !file.HasNewAnchor(c.PrimaryLine) {
				return nil, fmt.Errorf("%s: primaryLine %d is not a verified new-side line within primary evidence", label, c.PrimaryLine)
			}
		}
		for _, s := range c.SupportingEvidence {
			if _, ok := reg.byID[s]; !ok {
				return nil, fmt.Errorf("%s: forged supporting evidence id %q", label, s)
			}
		}
		if err := checkText("title", c.Title, maxTitleLen); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		if err := checkText("detail", c.Detail, maxTextLen); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		if err := checkText("remediation", c.Remediation, maxTextLen); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		id := identity(c)
		if seen[id] {
			return nil, fmt.Errorf("%s: duplicate candidate", label)
		}
		seen[id] = true
		kept = append(kept, c)
	}
	return kept, nil
}

// applyPolicyFilters drops candidates that fail their kind's publication
// policy. Drops are recorded as diagnostics, never repaired. A review-pass
// candidate citing new-side evidence must carry its exact primaryLine
// (QALAMIO-75): without it the host would publish the finding at the hunk
// start, anchoring the comment far from the offending operation.
func applyPolicyFilters(cands []Candidate, reg *evidenceRegistry, diag func(string)) []Candidate {
	out := make([]Candidate, 0, len(cands))
	simplifications := 0
	for _, c := range cands {
		drop := func(reason string) {
			diag(fmt.Sprintf("dropped %s candidate %q: %s", c.Kind, c.Title, reason))
		}
		if c.Kind != "security" {
			if ev := reg.byID[c.PrimaryEvidence]; ev.Side == "new" && c.PrimaryLine == 0 {
				drop("new-side evidence without a primaryLine anchor")
				continue
			}
		}
		switch c.Kind {
		case "security":
			if len(c.Preconditions) == 0 || strings.TrimSpace(c.Preconditions[0]) == "" {
				drop("no attacker precondition")
				continue
			}
			if strings.TrimSpace(c.Remediation) == "" {
				drop("no remediation")
				continue
			}
		case "correctness", "performance":
			// QALAMIO-72: completeness is judged on structured fields, not
			// phrasing. A defect claim must carry its confirmation path;
			// the trigger/cause/impact judgment stays with the model and
			// the human reviewer.
			if strings.TrimSpace(c.Verification) == "" {
				drop("defect claim without a verification step")
				continue
			}
		case "simplification":
			if c.Severity != "trivial" || c.Confidence != "high" {
				drop("simplifications are trivial/high-confidence only")
				continue
			}
			if protectedControlRemoved(c.Detail) {
				drop("would remove a protected control")
				continue
			}
			simplifications++
			if simplifications > maxSimplifications {
				drop("simplification cap exceeded")
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

var protectedControl = regexp.MustCompile(`(?i)remove|delete|drop|skip|bypass`)

// protectedControlRemoved rejects simplifications whose detail proposes
// removing a validation, authorization, bounds, error, cancellation,
// synchronization, audit, or redaction step.
//
// Kept as a wording scan by design (QALAMIO-72): whether a simplification
// weakens a protective control is semantic, so the host cannot decide it
// from structured fields — this is a deliberately conservative safety net.
// A false positive only costs optional advice; a false negative would cost
// a real control. It never touches defect or security candidates.
func protectedControlRemoved(detail string) bool {
	if !protectedControl.MatchString(detail) {
		return false
	}
	for _, word := range []string{"validation", "authoriz", "bounds", "check", "error", "cancel", "lock", "synchron", "audit", "redact", "sanitiz", "escap"} {
		if strings.Contains(strings.ToLower(detail), word) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Second-opinion triggers (pure functions — they request inspection, they
// never assert a defect, assign severity, or suppress findings)
// ---------------------------------------------------------------------------

var sensitiveSurface = regexp.MustCompile(`(?i)(auth|token|secret|credential|password|session|cookie|csrf|exec|command|shell|crypto|tls|upload|deserialize|sanitiz|escape)`)

// NeedsSecuritySecondOpinion: auto runs corroboration when the diff
// touches authentication/authorization, secrets, command execution,
// unsafe input handling, CI permission changes, or when the primary
// emitted a critical/major security candidate.
func NeedsSecuritySecondOpinion(rc *ReviewContext, cands []Candidate) bool {
	for _, f := range rc.Files {
		if sensitiveSurface.MatchString(f.Path) {
			return true
		}
	}
	for _, c := range cands {
		if c.Kind == "security" && (c.Severity == "critical" || c.Severity == "major") {
			return true
		}
	}
	return false
}

var riskyCorrectness = regexp.MustCompile(`(?i)(data loss|concurren|race|deadlock|persist|transaction|cancel|timeout|resource|close|leak|contract|api)`)

// NeedsReviewSecondOpinion: auto runs corroboration for critical/major
// candidates involving data loss, concurrency, persistence, cancellation,
// resource ownership, or changed public contracts.
func NeedsReviewSecondOpinion(rc *ReviewContext, cands []Candidate) bool {
	for _, c := range cands {
		if c.Kind == "security" || c.Kind == "simplification" {
			continue
		}
		if c.Severity != "critical" && c.Severity != "major" {
			continue
		}
		if riskyCorrectness.MatchString(c.Title + " " + c.Detail) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Reconciliation: corroborators never veto, inflate, or manufacture
// consensus. Same root cause (kind, file, and changed line) merges —
// marked corroborated, primary severity kept; disagreements and unique
// findings from either side stay.
// ---------------------------------------------------------------------------

// normalizedTitle collapses case and whitespace for exact-agreement
// checks.
func normalizedTitle(t string) string {
	return strings.Join(strings.Fields(strings.ToLower(t)), " ")
}

// identity is the within-output duplicate identity (QALAMIO-72):
// line-carrying candidates dedupe on their verified anchor — the same
// defect at the same changed line is one problem regardless of phrasing.
// Candidates without a line (security, old-side) have no structured field
// that distinguishes two real problems in one hunk, so they dedupe on
// verbatim title agreement only.
// candidateTag is the stable part of a finding's ID: the hash of the
// candidate's root-cause identity. The same problem keeps its ID across
// partial and final publishes, whatever order its batch finished in.
func candidateTag(c Candidate) string {
	return strings.ToUpper(HashDiff(identity(c))[:8])
}

func identity(c Candidate) string {
	if c.PrimaryLine != 0 {
		return c.Kind + "|" + c.PrimaryEvidence + "|" + strconv.Itoa(c.PrimaryLine)
	}
	return c.Kind + "|" + c.PrimaryEvidence + "|" + normalizedTitle(c.Title)
}

// sameRootCause reports whether two candidates describe one problem: same
// kind, in the same changed file, and — for line-carrying candidates — at
// the same changed line. New-side lines are global new-file line numbers,
// so the comparison spans evidence ranges. Candidates without a line
// corroborate only on identical evidence and verbatim title agreement;
// differently phrased findings stay distinct (QALAMIO-72).
func sameRootCause(p, s Candidate, reg *evidenceRegistry) bool {
	if p.Kind != s.Kind || !reg.sameFile(p.PrimaryEvidence, s.PrimaryEvidence) {
		return false
	}
	if p.PrimaryLine != 0 && s.PrimaryLine != 0 {
		return p.PrimaryLine == s.PrimaryLine
	}
	return p.PrimaryEvidence == s.PrimaryEvidence &&
		p.PrimaryLine == s.PrimaryLine &&
		normalizedTitle(p.Title) == normalizedTitle(s.Title)
}

// reconcile merges corroborated candidates and annotates provenance.
// primary candidates keep their severity; a corroborated match only adds
// the Corroborated label. Distinct second-opinion candidates are appended
// with their own identity.
func reconcile(primary, second []Candidate, reg *evidenceRegistry, diag func(string)) []Candidate {
	used := make([]bool, len(second))
	out := make([]Candidate, 0, len(primary)+len(second))
	for _, p := range primary {
		corroborated := false
		for i, s := range second {
			if used[i] || !sameRootCause(p, s, reg) {
				continue
			}
			used[i] = true
			corroborated = true
		}
		if corroborated {
			p.Verification = strings.TrimSpace(p.Verification + " Corroborated by an independent second-opinion model.")
		}
		out = append(out, p)
	}
	for i, s := range second {
		if !used[i] {
			out = append(out, s)
			diag(fmt.Sprintf("second-opinion-only candidate kept: %q", s.Title))
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Go-side mapping into the public artifact shapes
// ---------------------------------------------------------------------------

// askedQuestion returns the candidate's question when its risk is high enough
// to interrupt a person. Any other question is dropped with a diagnostic; the
// finding it came with stays.
func askedQuestion(c Candidate, diag func(string)) string {
	question := strings.TrimSpace(c.HumanQuestion)
	if question == "" || enumIn(c.QuestionRisk, "high", "critical") {
		return question
	}
	diag(fmt.Sprintf("question on %q not shown: risk is %q, only high and critical are", c.Title, c.QuestionRisk))
	return ""
}

// anchorLine is the new-side line a candidate is shown at: its verified line,
// else where its evidence sits in the new file. Every evidence range covers one
// hunk, so the line always falls inside the cited hunk.
func anchorLine(c Candidate, reg *evidenceRegistry) int {
	ev := reg.byID[c.PrimaryEvidence]
	switch {
	case c.PrimaryLine > 0:
		return c.PrimaryLine
	case ev.Side == "new":
		return ev.Start
	case ev.InsertionPoint > 0:
		return ev.InsertionPoint
	}
	// Removed lines in a hunk that also has new-side lines: the manifest lists
	// that hunk's new-side range right before its old-side one.
	refs := reg.file[c.PrimaryEvidence].Evidence
	for i := 1; i < len(refs); i++ {
		if refs[i].ID == ev.ID && refs[i-1].Side == "new" {
			return refs[i-1].Start
		}
	}
	// Whole-file deletions have no surviving line; the finding renders at the
	// top of the file card (documented limitation).
	return 1
}

// mapSecurityCandidates maps validated security candidates into the
// legacy High/Critical public concern shape. Lower severities are a
// documented legacy limitation and are dropped with a diagnostic.
func mapSecurityCandidates(cands []Candidate, reg *evidenceRegistry, layerByFile map[string]int, diag func(string)) []changestack.SecurityConcern {
	out := []changestack.SecurityConcern{}
	for _, c := range cands {
		if c.Kind != "security" {
			continue
		}
		if c.Severity != "critical" && c.Severity != "major" {
			diag(fmt.Sprintf("security candidate %q is %s; the legacy schema reports High/Critical only", c.Title, c.Severity))
			continue
		}
		file := reg.file[c.PrimaryEvidence]
		detail := c.Detail
		if len(c.Preconditions) > 0 {
			detail += " Preconditions: " + strings.Join(c.Preconditions, "; ") + "."
		}
		if c.Remediation != "" {
			detail += " Remediation: " + c.Remediation
		}
		out = append(out, changestack.SecurityConcern{
			ID:       "SEC-" + candidateTag(c),
			Title:    c.Title,
			Detail:   detail,
			Severity: severityToLegacy(c.Severity),
			Status:   "Observed",
			Files:    []string{file.Path},
			Line:     anchorLine(c, reg),
			LayerID:  layerForFile(file.Path, layerByFile),
			Evidence: evidenceIDs(c, reg),
			Question: askedQuestion(c, diag),
		})
	}
	return out
}

// mapReviewCandidates maps validated correctness/performance/
// simplification candidates into the public finding shape, resolving
// file and line from trusted evidence (deletion-only ranges anchor to
// their insertion point).
func mapReviewCandidates(cands []Candidate, reg *evidenceRegistry, layerByFile map[string]int, diag func(string)) []changestack.Finding {
	out := []changestack.Finding{}
	for _, c := range cands {
		if c.Kind == "security" {
			continue
		}
		file := reg.file[c.PrimaryEvidence]
		labels := map[string][]string{
			"correctness":    {"Correctness"},
			"performance":    {"Performance"},
			"simplification": {"Simplification", "Optional"},
		}[c.Kind]
		status := "Needs author action"
		severity := c.Severity
		if c.Kind == "simplification" {
			status = "Informational"
			severity = "trivial"
		}
		if strings.Contains(c.Verification, "Corroborated") {
			labels = append(append([]string{}, labels...), "Corroborated")
		}
		out = append(out, changestack.Finding{
			ID:       "REV-" + candidateTag(c),
			Severity: severity,
			File:     file.Path,
			Line:     anchorLine(c, reg),
			Title:    c.Title,
			Detail:   c.Detail,
			Status:   status,
			Labels:   labels,
			LayerID:  layerForFile(file.Path, layerByFile),
			Question: askedQuestion(c, diag),
		})
	}
	return out
}

func severityToLegacy(s string) string {
	if s == "critical" {
		return "Critical"
	}
	return "High"
}

func layerForFile(path string, layerByFile map[string]int) int {
	if id, ok := layerByFile[path]; ok {
		return id
	}
	return 0
}

// evidenceIDs lists the candidate's evidence IDs that exist in the
// registry, primary first.
func evidenceIDs(c Candidate, reg *evidenceRegistry) []string {
	ids := []string{}
	if _, ok := reg.byID[c.PrimaryEvidence]; ok {
		ids = append(ids, c.PrimaryEvidence)
	}
	for _, s := range c.SupportingEvidence {
		if _, ok := reg.byID[s]; ok {
			ids = append(ids, s)
		}
	}
	sort.Strings(ids[1:])
	return ids
}

// sameFile reports whether two evidence IDs resolve to the same changed
// file in this registry.
func (r *evidenceRegistry) sameFile(a, b string) bool {
	ea, oka := r.byID[a]
	eb, okb := r.byID[b]
	return oka && okb && ea.FileID == eb.FileID
}
