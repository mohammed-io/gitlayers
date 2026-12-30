package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ModelSettings is the global model/effort selection, the JSON shape of the
// [harness] tables in ~/.letsreview/config.toml:
//
//	[harness]                 name/model/reasoning -> DefaultProvider/Model/Effort
//	[harness.<step>]          name/model/reasoning -> Steps[step]
//	[harness.providers.<id>]  model/reasoning, and <step> / <step>_reasoning
//	                          -> Providers[id]
type ModelSettings struct {
	DefaultProvider string                    `json:"defaultProvider"`
	DefaultModel    string                    `json:"defaultModel"`
	DefaultEffort   string                    `json:"defaultEffort"`
	Steps           map[string]ModelStep      `json:"steps"`
	Providers       map[string]ProviderModels `json:"providers"`
}

// ModelStep pins one pipeline step to a provider, model and effort.
// Disabled switches the step off ([harness.<step>] enabled = false); layers
// can never be disabled.
type ModelStep struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Effort   string `json:"effort"`
	Disabled bool   `json:"disabled"`
	// ForEngineer is [harness.<step>] for_engineer; absent keeps the default.
	ForEngineer *bool `json:"forEngineer,omitempty"`
}

// ProviderModels holds a provider's default model/effort and per-step
// overrides.
type ProviderModels struct {
	Model  string                  `json:"model"`
	Effort string                  `json:"effort"`
	Steps  map[string]ProviderStep `json:"steps"`
}

// ProviderStep is a per-step model/effort under one provider.
type ProviderStep struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

// providerIDs are the harness providers letsreview can drive.
var providerIDs = []string{"agy", "opencode", "codex", "claude"}

// stepNames are the pipeline steps that can carry a model/effort pin.
var stepNames = []string{"layers", "describe", "security", "review", "diagrams"}

// toggleStepNames are the steps that run no model: they can be switched off
// and carry nothing else.
var toggleStepNames = []string{"deps"}

// providerSet is the TOML shape of all [harness.providers.<id>] tables.
type providerSet map[string]providerFile

// providerFile is one [harness.providers.<id>] table. Each step key holds
// the step's model; its effort lives in the sibling <step>_reasoning key.
type providerFile struct {
	Model           string `toml:"model"`
	Reasoning       string `toml:"reasoning"`
	Layers          string `toml:"layers"`
	LayersReasoning string `toml:"layers_reasoning"`
	Describe        string `toml:"describe"`
	DescribeReason  string `toml:"describe_reasoning"`
	Security        string `toml:"security"`
	SecurityReason  string `toml:"security_reasoning"`
	Review          string `toml:"review"`
	ReviewReason    string `toml:"review_reasoning"`
	Diagrams        string `toml:"diagrams"`
	DiagramsReason  string `toml:"diagrams_reasoning"`
}

// stepValues maps step name to the model and effort stored in a providerFile.
func (p providerFile) stepValues() map[string]ProviderStep {
	return map[string]ProviderStep{
		"layers":   {Model: p.Layers, Effort: p.LayersReasoning},
		"describe": {Model: p.Describe, Effort: p.DescribeReason},
		"security": {Model: p.Security, Effort: p.SecurityReason},
		"review":   {Model: p.Review, Effort: p.ReviewReason},
		"diagrams": {Model: p.Diagrams, Effort: p.DiagramsReason},
	}
}

func (p providerFile) toModels() ProviderModels {
	steps := map[string]ProviderStep{}
	for name, st := range p.stepValues() {
		if st != (ProviderStep{}) {
			steps[name] = st
		}
	}
	return ProviderModels{Model: p.Model, Effort: p.Reasoning, Steps: steps}
}

func mergeProvider(dst, src providerFile) providerFile {
	pick := func(d *string, s string) {
		if s != "" {
			*d = s
		}
	}
	pick(&dst.Model, src.Model)
	pick(&dst.Reasoning, src.Reasoning)
	pick(&dst.Layers, src.Layers)
	pick(&dst.LayersReasoning, src.LayersReasoning)
	pick(&dst.Describe, src.Describe)
	pick(&dst.DescribeReason, src.DescribeReason)
	pick(&dst.Security, src.Security)
	pick(&dst.SecurityReason, src.SecurityReason)
	pick(&dst.Review, src.Review)
	pick(&dst.ReviewReason, src.ReviewReason)
	pick(&dst.Diagrams, src.Diagrams)
	pick(&dst.DiagramsReason, src.DiagramsReason)
	return dst
}

// ModelsFor converts one harness table (the merged view) into ModelSettings.
// Empty provider tables are dropped.
func ModelsFor(h Harness) ModelSettings {
	passes := map[string]Pass{
		"layers":   h.Layers,
		"describe": h.Describe,
		"security": h.Security,
		"review":   h.Review,
		"diagrams": h.Diagrams,
		"deps":     h.Deps,
	}
	steps := map[string]ModelStep{}
	for name, p := range passes {
		if p.Name != "" || p.Model != "" || p.Reasoning != "" || p.Enabled != nil || p.ForEngineer != nil {
			steps[name] = ModelStep{
				Provider:    p.Name,
				Model:       p.Model,
				Effort:      p.Reasoning,
				Disabled:    !h.StepEnabled(name),
				ForEngineer: p.ForEngineer,
			}
		}
	}
	providers := map[string]ProviderModels{}
	if h.Providers != nil {
		for id, pf := range *h.Providers {
			if pm := pf.toModels(); pm.Model != "" || pm.Effort != "" || len(pm.Steps) > 0 {
				providers[id] = pm
			}
		}
	}
	return ModelSettings{
		DefaultProvider: h.Name,
		DefaultModel:    h.Model,
		DefaultEffort:   h.Reasoning,
		Steps:           steps,
		Providers:       providers,
	}
}

// Resolve returns the provider, model and effort for step. Each field takes
// the first non-empty value of: explicit step, provider step, provider
// default, global default. Global model/effort apply only when the resolved
// provider is the default provider (or no default provider is set), so one
// provider's model never leaks into another.
func (s ModelSettings) Resolve(step string) (provider, model, effort string) {
	st := s.Steps[step]
	provider = firstNonEmpty(st.Provider, s.DefaultProvider)
	pm := s.Providers[provider]
	ps := pm.Steps[step]
	global := provider == s.DefaultProvider || s.DefaultProvider == ""
	fallbackModel, fallbackEffort := "", ""
	if global {
		fallbackModel, fallbackEffort = s.DefaultModel, s.DefaultEffort
	}
	model = firstNonEmpty(st.Model, ps.Model, pm.Model, fallbackModel)
	effort = firstNonEmpty(st.Effort, ps.Effort, pm.Effort, fallbackEffort)
	return provider, model, effort
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// globalConfigOrNone returns the global config path, or an error when the
// home directory cannot be resolved.
func globalConfigOrNone() (string, error) {
	p := globalConfigPath()
	if p == "" {
		return "", errors.New("global config path unavailable: home directory unknown")
	}
	return p, nil
}

// LoadModelSettings reads model settings from the global config only. A
// missing file yields empty settings.
func LoadModelSettings() (ModelSettings, error) {
	path, err := globalConfigOrNone()
	if err != nil {
		return ModelSettings{}, err
	}
	cfg := Config{}
	if err := mergeFile(&cfg, path); err != nil {
		return ModelSettings{}, err
	}
	settings := ModelsFor(cfg.Harness)
	if err := validateModelSettings(settings); err != nil {
		return ModelSettings{}, fmt.Errorf("%s: %w", path, err)
	}
	return settings, nil
}

// SaveModelSettings writes settings into the global config. It edits only
// the managed keys in place, so comments, unrelated keys and the file mode
// survive; the result is strictly re-decoded before an atomic rename.
func SaveModelSettings(s ModelSettings) error {
	if err := validateModelSettings(s); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidModelSettings, err)
	}
	path, err := globalConfigOrNone()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	raw, perm, err := readExisting(path)
	if err != nil {
		return err
	}
	next := renderModelSettings(raw, s)
	if _, err := decodeConfig([]byte(next), path); err != nil {
		return fmt.Errorf("refusing to write invalid config: %w", err)
	}
	return writeFileAtomic(path, []byte(next), perm)
}

func validProvider(id string) bool {
	return id == "" || slices.Contains(providerIDs, id)
}

func validStep(name string) bool {
	return slices.Contains(stepNames, name) || slices.Contains(toggleStepNames, name)
}

// maxValueLength matches the web settings form (MAX_VALUE_LENGTH).
const maxValueLength = 200

// validText accepts single-line values of at most maxValueLength bytes.
func validText(v string) bool {
	return len(v) <= maxValueLength && !strings.ContainsFunc(v, unicode.IsControl)
}

// ErrInvalidModelSettings marks settings rejected by validation, so callers
// can answer 400 instead of 500.
var ErrInvalidModelSettings = errors.New("invalid model settings")

// validateModelSettings rejects provider ids outside agy/opencode/codex/
// claude (empty is allowed where a provider is optional), unknown steps and
// values that cannot be written as TOML strings.
func validateModelSettings(s ModelSettings) error {
	if !validProvider(s.DefaultProvider) {
		return fmt.Errorf("unsupported default provider %q (want agy, opencode, codex, claude or empty)", s.DefaultProvider)
	}
	if !validText(s.DefaultModel) || !validText(s.DefaultEffort) {
		return errors.New("default model/effort must be single-line text")
	}
	for name, st := range s.Steps {
		if !validStep(name) {
			return fmt.Errorf("unknown step %q", name)
		}
		if name == "layers" && st.Disabled {
			return errors.New("step \"layers\" cannot be disabled: every run starts with layering")
		}
		if slices.Contains(toggleStepNames, name) && (st.Provider != "" || st.Model != "" || st.Effort != "") {
			return fmt.Errorf("step %q runs no model: it takes only disabled", name)
		}
		if !validProvider(st.Provider) {
			return fmt.Errorf("step %q: unsupported provider %q (want agy, opencode, codex, claude or empty)", name, st.Provider)
		}
		if !validText(st.Model) || !validText(st.Effort) {
			return fmt.Errorf("step %q: model/effort must be single-line text", name)
		}
	}
	for id, pm := range s.Providers {
		if !slices.Contains(providerIDs, id) {
			return fmt.Errorf("unsupported provider %q (want agy, opencode, codex or claude)", id)
		}
		if !validText(pm.Model) || !validText(pm.Effort) {
			return fmt.Errorf("provider %q: model/effort must be single-line text", id)
		}
		for name, st := range pm.Steps {
			if !validStep(name) {
				return fmt.Errorf("provider %q: unknown step %q", id, name)
			}
			if !validText(st.Model) || !validText(st.Effort) {
				return fmt.Errorf("provider %q step %q: model/effort must be single-line text", id, name)
			}
		}
	}
	return nil
}

// tableEdit is the desired value of every managed key in one TOML table.
type tableEdit struct {
	table  string
	values map[string]string
	keys   []string
	// literals are keys whose value is already a TOML literal (a bare
	// boolean); an empty literal removes the key.
	literals map[string]string
}

func modelEdits(s ModelSettings) []tableEdit {
	harness := tableEdit{
		table:  "harness",
		keys:   []string{"name", "model", "reasoning"},
		values: map[string]string{"name": s.DefaultProvider, "model": s.DefaultModel, "reasoning": s.DefaultEffort},
	}
	passes := make([]tableEdit, 0, len(stepNames))
	for _, step := range stepNames {
		st := s.Steps[step]
		// Absent `enabled` means enabled, so an enabled step drops the key.
		enabled := ""
		if st.Disabled {
			enabled = "false"
		}
		forEngineer := ""
		if st.ForEngineer != nil {
			forEngineer = strconv.FormatBool(*st.ForEngineer)
		}
		passes = append(passes, tableEdit{
			table:    "harness." + step,
			keys:     []string{"name", "model", "reasoning"},
			values:   map[string]string{"name": st.Provider, "model": st.Model, "reasoning": st.Effort},
			literals: map[string]string{"enabled": enabled, "for_engineer": forEngineer},
		})
	}
	for _, step := range toggleStepNames {
		enabled := ""
		if s.Steps[step].Disabled {
			enabled = "false"
		}
		passes = append(passes, tableEdit{
			table:    "harness." + step,
			literals: map[string]string{"enabled": enabled},
		})
	}
	providers := make([]tableEdit, 0, len(providerIDs))
	for _, id := range providerIDs {
		pm := s.Providers[id]
		values := map[string]string{"model": pm.Model, "reasoning": pm.Effort}
		keys := []string{"model", "reasoning"}
		for _, step := range stepNames {
			values[step] = pm.Steps[step].Model
			values[step+"_reasoning"] = pm.Steps[step].Effort
			keys = append(keys, step, step+"_reasoning")
		}
		providers = append(providers, tableEdit{table: "harness.providers." + id, keys: keys, values: values})
	}
	return append(append([]tableEdit{harness}, passes...), providers...)
}

// renderModelSettings applies every managed key to raw, leaving all other
// lines (comments, unrelated keys, commented-out examples) untouched.
func renderModelSettings(raw string, s ModelSettings) string {
	lines := splitLines(raw)
	for _, e := range modelEdits(s) {
		for _, k := range e.keys {
			lines = setKey(lines, e.table, k, e.values[k])
		}
		for k, literal := range e.literals {
			lines = setLiteral(lines, e.table, k, literal)
		}
	}
	return joinLines(lines)
}

var headerRe = regexp.MustCompile(`^\s*\[\s*([^\[\]]+?)\s*\]\s*(#.*)?$`)

func headerName(line string) (string, bool) {
	m := headerRe.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// setKey sets key in table to the string value; an empty value removes the
// key.
func setKey(lines []string, table, key, value string) []string {
	if value == "" {
		return setLiteral(lines, table, key, "")
	}
	return setLiteral(lines, table, key, tomlQuote(value))
}

// setLiteral sets key in table to literal, an already-rendered TOML value.
// An empty literal removes the key. A missing table is appended, a missing
// key is inserted under its header.
func setLiteral(lines []string, table, key, literal string) []string {
	h := slices.IndexFunc(lines, func(l string) bool {
		n, ok := headerName(l)
		return ok && n == table
	})
	if h < 0 {
		if literal == "" {
			return lines
		}
		return appendSection(lines, table, key, literal)
	}
	end := slices.IndexFunc(lines[h+1:], func(l string) bool {
		_, ok := headerName(l)
		return ok
	})
	if end < 0 {
		end = len(lines)
	} else {
		end += h + 1
	}
	k := findKey(lines, h+1, end, key)
	switch {
	case k < 0 && literal == "":
		return lines
	case k < 0:
		return slices.Insert(lines, h+1, key+` = `+literal)
	case literal == "":
		return slices.Delete(slices.Clone(lines), k, k+1)
	default:
		out := slices.Clone(lines)
		out[k] = replaceValue(lines[k], key, literal)
		return out
	}
}

// findKey returns the index of the line in [from, to) assigning key, or -1.
// Commented-out examples never match.
func findKey(lines []string, from, to int, key string) int {
	re := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(key) + `\s*=`)
	for i := from; i < to; i++ {
		if re.MatchString(lines[i]) {
			return i
		}
	}
	return -1
}

// replaceValue swaps the value of a `key = value  # comment` line for the
// TOML literal, keeping the prefix and trailing comment.
func replaceValue(line, key, literal string) string {
	re := regexp.MustCompile(`^(\s*` + regexp.QuoteMeta(key) + `\s*=\s*)("(?:[^"\\]|\\.)*"|'[^']*'|[^"'#\s][^#]*?)(\s*(?:#.*)?)$`)
	m := re.FindStringSubmatch(line)
	if m == nil {
		return key + ` = ` + literal
	}
	return m[1] + literal + m[3]
}

func appendSection(lines []string, table, key, literal string) []string {
	block := []string{"[" + table + "]", key + ` = ` + literal}
	if len(lines) > 0 && lines[len(lines)-1] != "" {
		block = append([]string{""}, block...)
	}
	return append(slices.Clone(lines), block...)
}

func tomlQuote(v string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
}

func splitLines(raw string) []string {
	if raw == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
}

func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// readExisting returns the file contents and its permission bits. A missing
// file yields empty contents and the default 0644 mode.
func readExisting(path string) (string, os.FileMode, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", 0o644, nil
	}
	if err != nil {
		return "", 0, fmt.Errorf("stat %s: %w", path, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", 0, fmt.Errorf("read %s: %w", path, err)
	}
	return string(raw), info.Mode().Perm(), nil
}

// writeFileAtomic writes data to a sibling temp file with perm and renames
// it over path, so readers see either the old or the new file.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".config.toml.tmp-*")
	if err != nil {
		return fmt.Errorf("create temp config in %s: %w", dir, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return fmt.Errorf("chmod temp config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync temp config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp config: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
