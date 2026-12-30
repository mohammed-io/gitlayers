package layergen

import (
	_ "embed"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

// readableRules asks for easy, human-sounding text.
//
//go:embed prompts/writing.txt
var readableRules string

// engineerRules asks for what a new engineer on the team needs from that text.
//
//go:embed prompts/for-engineer.txt
var engineerRules string

// WritingRules is how every prompt asks for text a person can follow.
var WritingRules = readableRules

// WritingFor is WritingRules, plus the engineer's rules when asked.
func WritingFor(engineer bool) string {
	if !engineer {
		return WritingRules
	}
	return WritingRules + "\n" + engineerRules
}

// ForEngineer reports whether a pass writes for a new engineer. Unset, the
// passes that explain do and the finding passes do not: plain wording can
// blur the exact condition that makes a finding matter. A second opinion
// follows its pass.
func (o Options) ForEngineer(pass PassName) bool {
	pass = PassName(strings.TrimSuffix(string(pass), "-second"))
	if on, ok := o.Engineer[pass]; ok {
		return on
	}
	return pass == PassLayers || pass == PassDescribe || pass == PassDiagrams
}

// addressed adds the engineer's rules to a rendered pass prompt that wants them.
func (p *Pipeline) addressed(pass PassName, prompt string) string {
	return strings.Replace(prompt, WritingRules, WritingFor(p.opts.ForEngineer(pass)), 1)
}

const maxProjectContext = 1500

// ProjectContext is the start of the repository's README, so a prompt that
// sees only a diff can still speak in the project's own terms. It is empty
// when there is no README; links that leave the repository are not followed.
func ProjectContext(repo string) string {
	root, err := os.OpenRoot(repo)
	if err != nil {
		return ""
	}
	defer root.Close()
	f, err := root.Open("README.md")
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxProjectContext))
	if err != nil {
		return ""
	}
	// The cut may split a character in two.
	for len(data) > 0 && !utf8.Valid(data) {
		data = data[:len(data)-1]
	}
	return strings.TrimSpace(string(data))
}
