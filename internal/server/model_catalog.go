package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Model catalog for the settings page. Models and effort levels are read
// from each provider's own ACP adapter: `initialize` + `session/new` (and,
// for OpenCode, `session/set_config_option` per model), no prompts.
// Nothing is hardcoded; a provider that cannot be probed returns an empty
// list with a note.

const (
	catalogCacheTTL  = 5 * time.Minute
	catalogMaxModels = 2000
	acpMaxLineBytes  = 16 << 20
	acpProtocolVer   = 1
	acpInitializeID  = 1
	acpSessionNewID  = 2
)

// acpProbeTimeout bounds one adapter probe unless the spec sets its own.
// acpCallTimeout bounds one request within a probe. Both are variables so
// tests can shorten them.
var (
	acpProbeTimeout = 15 * time.Second
	acpCallTimeout  = 10 * time.Second
)

// acpSpec is the fixed argv for one provider's ACP adapter. Never built
// from user input; the provider path value is only a map key.
type acpSpec struct {
	bin  string
	args []string
	// timeout overrides acpProbeTimeout when non-zero.
	timeout time.Duration
	// effortLabel overrides the adapter's own name for the effort option.
	effortLabel string
	// perModelEffort: the adapter reports effort only for the session's
	// current model, so each model is switched to and read in turn.
	perModelEffort bool
}

var acpSpecs = map[string]acpSpec{
	"opencode": {
		bin: "opencode", args: []string{"acp"},
		timeout: 90 * time.Second, effortLabel: "Variant", perModelEffort: true,
	},
	"agy":    {bin: "agy", args: []string{"acp", "--sandbox"}, perModelEffort: true},
	"codex":  {bin: "codex-acp", perModelEffort: true},
	"claude": {bin: "claude-agent-acp", perModelEffort: true},
}

// effortOption is one reasoning/thinking level, labelled by the provider.
type effortOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type modelOption struct {
	ID            string         `json:"id"`
	Label         string         `json:"label"`
	Vendor        string         `json:"vendor,omitempty"`
	Efforts       []effortOption `json:"efforts"`
	DefaultEffort string         `json:"defaultEffort"`
}

type catalogResponse struct {
	Models      []modelOption `json:"models"`
	EffortLabel string        `json:"effortLabel"`
	Source      string        `json:"source"`
	Note        string        `json:"note,omitempty"`
}

// ---- ACP wire types (only the fields we read) ----

type rpcMessage struct {
	ID     *int            `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

type acpOptionValue struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

type acpConfigOption struct {
	ID           string           `json:"id"`
	Name         string           `json:"name"`
	Category     string           `json:"category"`
	CurrentValue string           `json:"currentValue"`
	Options      []acpOptionValue `json:"options"`
}

type acpAvailableModel struct {
	ModelID string `json:"modelId"`
	Name    string `json:"name"`
}

type acpSessionResult struct {
	SessionID     string            `json:"sessionId"`
	ConfigOptions []acpConfigOption `json:"configOptions"`
	Models        *struct {
		AvailableModels []acpAvailableModel `json:"availableModels"`
		CurrentModelID  string              `json:"currentModelId"`
	} `json:"models"`
}

// modelEffort is the effort list the adapter reports for one model.
type modelEffort struct {
	efforts []effortOption
	current string
}

// ---- handler and cache ----

var modelCatalogCache = newCatalogCache(catalogCacheTTL)

// modelCatalog serves GET /api/settings/models/{provider}. ?refresh=1
// bypasses the cache. Unknown providers are 404; probe failures are 200
// with source "unavailable".
func (s *Server) modelCatalog(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	if _, ok := acpSpecs[provider]; !ok {
		http.Error(w, "unknown provider", http.StatusNotFound)
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1"
	resp := modelCatalogCache.get(provider, refresh, func() catalogResponse {
		// Background context: a client disconnect must not cache a cancelled probe.
		return fetchProviderCatalog(context.Background(), provider)
	})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

type cachedCatalog struct {
	at   time.Time
	resp catalogResponse
}

type catalogCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	now     func() time.Time
	entries map[string]cachedCatalog
}

func newCatalogCache(ttl time.Duration) *catalogCache {
	return &catalogCache{ttl: ttl, now: time.Now, entries: map[string]cachedCatalog{}}
}

// get returns a fresh cached entry unless refresh is set or it expired.
func (c *catalogCache) get(provider string, refresh bool, load func() catalogResponse) catalogResponse {
	if !refresh {
		c.mu.Lock()
		e, ok := c.entries[provider]
		c.mu.Unlock()
		if ok && c.now().Sub(e.at) < c.ttl {
			return e.resp
		}
	}
	resp := load()
	c.mu.Lock()
	c.entries[provider] = cachedCatalog{at: c.now(), resp: resp}
	c.mu.Unlock()
	return resp
}

// ---- probing ----

func fetchProviderCatalog(ctx context.Context, provider string) catalogResponse {
	spec := acpSpecs[provider]
	var perModel map[string]modelEffort
	var collect func(*acpClient, acpSessionResult)
	if spec.perModelEffort {
		collect = func(c *acpClient, res acpSessionResult) {
			perModel = effortPerModel(c, res)
		}
	}
	res, err := runACPSession(ctx, spec, collect)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return unavailable(spec.bin + " not on PATH")
	case errors.Is(err, context.DeadlineExceeded):
		return unavailable(spec.bin + " ACP probe timed out")
	case err != nil:
		return unavailable(spec.bin + " ACP probe failed: " + err.Error())
	}
	resp := present(buildCatalog(spec, res, perModel))
	if len(resp.Models) == 0 {
		return unavailable(spec.bin + " reported no models")
	}
	if spec.perModelEffort && len(perModel) < len(resp.Models) {
		resp.Note = fmt.Sprintf("%s effort levels read for %d of %d models",
			spec.bin, len(perModel), len(resp.Models))
	}
	return resp
}

func unavailable(note string) catalogResponse {
	return catalogResponse{Models: []modelOption{}, Source: "unavailable", Note: note}
}

// acpClient issues request/response calls on one adapter session.
type acpClient struct {
	ctx    context.Context
	stdin  io.Writer
	msgs   <-chan rpcMessage
	nextID int
}

// call sends one request and waits at most acpCallTimeout for its response.
func (c *acpClient) call(method string, params any) (json.RawMessage, error) {
	c.nextID++
	id := c.nextID
	if err := sendRPC(c.stdin, id, method, params); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(c.ctx, acpCallTimeout)
	defer cancel()
	m, err := awaitRPC(ctx, c.msgs, id)
	if err != nil {
		return nil, err
	}
	return m.Result, nil
}

// runACPSession starts the adapter, runs initialize and session/new in a
// temp cwd, then calls collect (if set) on the same session. The process
// is always killed on return.
func runACPSession(parent context.Context, spec acpSpec, collect func(*acpClient, acpSessionResult)) (acpSessionResult, error) {
	var out acpSessionResult
	path, err := exec.LookPath(spec.bin)
	if err != nil {
		return out, err
	}
	timeout := spec.timeout
	if timeout == 0 {
		timeout = acpProbeTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	dir, err := os.MkdirTemp("", "letsreview-acp-")
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(dir)

	cmd := exec.CommandContext(ctx, path, spec.args...)
	cmd.Dir = dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return out, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return out, err
	}
	if err := cmd.Start(); err != nil {
		return out, err
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	client := &acpClient{ctx: ctx, stdin: stdin, msgs: readRPC(ctx, stdout)}
	if _, err := client.call("initialize", map[string]any{
		"protocolVersion":    acpProtocolVer,
		"clientCapabilities": map[string]any{},
	}); err != nil {
		return out, err
	}
	raw, err := client.call("session/new", map[string]any{
		"cwd":        dir,
		"mcpServers": []any{},
	})
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("malformed session result")
	}
	if collect != nil {
		collect(client, out)
	}
	return out, nil
}

// effortPerModel switches the session to each model in turn and reads the
// effort options the adapter reports for it. A model whose switch errors
// or lacks effort is skipped. The loop stops at the first call timeout
// (adapter unresponsive) or when the probe deadline passes.
func effortPerModel(c *acpClient, res acpSessionResult) map[string]modelEffort {
	out := map[string]modelEffort{}
	modelOpt := findOption(res.ConfigOptions, "model", "model")
	for _, o := range keepIf(modelOpt.Options, func(o acpOptionValue) bool { return isValidID(o.Value) }) {
		if c.ctx.Err() != nil || len(out) >= catalogMaxModels {
			break
		}
		raw, err := c.call("session/set_config_option", map[string]any{
			"sessionId": res.SessionID,
			"configId":  modelOpt.ID,
			"value":     o.Value,
		})
		if errors.Is(err, context.DeadlineExceeded) {
			break
		}
		if err != nil {
			continue
		}
		var set struct {
			ConfigOptions []acpConfigOption `json:"configOptions"`
		}
		if json.Unmarshal(raw, &set) != nil {
			continue
		}
		effort := findOption(set.ConfigOptions, "", "thought_level")
		if effort.ID == "" {
			continue
		}
		out[o.Value] = modelEffort{efforts: validEfforts(effort), current: effort.CurrentValue}
	}
	return out
}

// readRPC decodes newline-delimited JSON-RPC messages; agent-initiated
// requests and unparseable lines are skipped.
func readRPC(ctx context.Context, r io.Reader) <-chan rpcMessage {
	msgs := make(chan rpcMessage, 4)
	go func() {
		defer close(msgs)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64<<10), acpMaxLineBytes)
		for sc.Scan() {
			var m rpcMessage
			if json.Unmarshal(sc.Bytes(), &m) != nil {
				continue
			}
			select {
			case msgs <- m:
			case <-ctx.Done():
				return
			}
		}
	}()
	return msgs
}

func sendRPC(w io.Writer, id int, method string, params any) error {
	return json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0", "id": id, "method": method, "params": params,
	})
}

func awaitRPC(ctx context.Context, msgs <-chan rpcMessage, id int) (rpcMessage, error) {
	for {
		select {
		case <-ctx.Done():
			return rpcMessage{}, ctx.Err()
		case m, ok := <-msgs:
			if !ok {
				// The reader also stops on ctx expiry; report that, not a close.
				if err := ctx.Err(); err != nil {
					return rpcMessage{}, err
				}
				return rpcMessage{}, errors.New("adapter closed stdout")
			}
			if m.Method != "" || m.ID == nil || *m.ID != id {
				continue
			}
			if len(m.Error) > 0 {
				return rpcMessage{}, errors.New("adapter returned an error")
			}
			return m, nil
		}
	}
}

// ---- mapping ACP session data to the catalog response ----

var (
	modelIDPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/#@+\[\]-]{0,199}$`)
	bracketEffortRe = regexp.MustCompile(`^(.+)\[([^\[\]]+)\]$`)
	trailingParenRe = regexp.MustCompile(`\s*\(([^()]*)\)\s*$`)
)

// buildCatalog maps one session result to the response. Shapes:
//   - a flat availableModels list (agy: "base-effort", codex: "base[effort]")
//   - a model configOption (opencode), with effort per model from perModel
//     when the spec asks for it, otherwise only for the current model.
func buildCatalog(spec acpSpec, res acpSessionResult, perModel map[string]modelEffort) catalogResponse {
	modelOpt := findOption(res.ConfigOptions, "model", "model")
	effortOpt := findOption(res.ConfigOptions, "", "thought_level")
	efforts := validEfforts(effortOpt)

	currentModel := modelOpt.CurrentValue
	var available []acpAvailableModel
	if res.Models != nil {
		available = res.Models.AvailableModels
		if res.Models.CurrentModelID != "" {
			currentModel = res.Models.CurrentModelID
		}
	}

	var models []modelOption
	if len(available) > 0 && len(perModel) == 0 {
		models = groupAvailable(available, efforts, currentModel, effortOpt.CurrentValue)
	} else {
		models = plainModels(modelOpt.Options, efforts, currentModel, effortOpt.CurrentValue, perModel)
	}
	if len(models) > catalogMaxModels {
		models = models[:catalogMaxModels]
	}
	label := effortOpt.Name
	if spec.effortLabel != "" {
		label = spec.effortLabel
	}
	return catalogResponse{
		Models:      models,
		EffortLabel: label,
		Source:      "discovered",
	}
}

func findOption(opts []acpConfigOption, id, category string) acpConfigOption {
	for _, o := range opts {
		if (id != "" && o.ID == id) || (category != "" && o.Category == category) {
			return o
		}
	}
	return acpConfigOption{}
}

func validEfforts(opt acpConfigOption) []effortOption {
	valid := keepIf(opt.Options, func(o acpOptionValue) bool { return isValidID(o.Value) })
	return mapSlice(valid, func(o acpOptionValue) effortOption {
		return effortOption{ID: o.Value, Label: displayLabel(o.Name, o.Value)}
	})
}

// groupAvailable folds "base-effort" / "base[effort]" entries into one
// model per base, keeping first-seen order and the provider's effort labels.
func groupAvailable(avail []acpAvailableModel, efforts []effortOption, current, currentEffort string) []modelOption {
	type parsed struct {
		family, effort, name string
	}
	entries := make([]parsed, 0, len(avail))
	for _, a := range avail {
		if !isValidID(a.ModelID) {
			continue
		}
		family, effort := splitModelID(a.ModelID, efforts)
		entries = append(entries, parsed{family: family, effort: effort, name: a.Name})
	}
	families := uniqueInOrder(mapSlice(entries, func(p parsed) string { return p.family }))
	curFamily, curEffort := splitModelID(current, efforts)
	if curEffort == "" {
		curEffort = currentEffort
	}

	return mapSlice(families, func(family string) modelOption {
		group := keepIf(entries, func(p parsed) bool { return p.family == family })
		effortIDs := uniqueInOrder(mapSlice(group, func(p parsed) string { return p.effort }))
		effortOpts := orderEfforts(effortIDs, efforts)
		label := family
		if len(group) > 0 {
			label = stripEffortSuffix(group[0].name, family, effortIDs, efforts)
		}
		def := ""
		if family == curFamily && slices.ContainsFunc(effortOpts, func(e effortOption) bool { return e.ID == curEffort }) {
			def = curEffort
		}
		return modelOption{ID: family, Label: label, Efforts: effortOpts, DefaultEffort: def}
	})
}

// plainModels maps a model configOption. With perModel set, every model
// gets the efforts read for it; otherwise only the current model gets the
// session-level effort list.
func plainModels(opts []acpOptionValue, efforts []effortOption, current, currentEffort string, perModel map[string]modelEffort) []modelOption {
	valid := keepIf(opts, func(o acpOptionValue) bool { return isValidID(o.Value) })
	return mapSlice(valid, func(o acpOptionValue) modelOption {
		m := modelOption{ID: o.Value, Label: displayLabel(o.Name, o.Value), Efforts: []effortOption{}}
		if perModel != nil {
			me, ok := perModel[o.Value]
			if !ok {
				return m
			}
			m.Efforts = me.efforts
			if slices.ContainsFunc(me.efforts, func(e effortOption) bool { return e.ID == me.current }) {
				m.DefaultEffort = me.current
			}
			return m
		}
		if o.Value == current {
			m.Efforts = efforts
			if slices.ContainsFunc(efforts, func(e effortOption) bool { return e.ID == currentEffort }) {
				m.DefaultEffort = currentEffort
			}
		}
		return m
	})
}

// splitModelID returns (base, effort). Bracket form is taken as-is; the
// dash form only splits when the suffix is one of the provider's efforts.
func splitModelID(id string, efforts []effortOption) (string, string) {
	if m := bracketEffortRe.FindStringSubmatch(id); m != nil {
		return m[1], m[2]
	}
	for _, e := range efforts {
		if base, ok := strings.CutSuffix(id, "-"+e.ID); ok && base != "" {
			return base, e.ID
		}
	}
	return id, ""
}

// orderEfforts keeps the provider's effort order; unknown ids follow.
func orderEfforts(ids []string, known []effortOption) []effortOption {
	ordered := keepIf(known, func(e effortOption) bool { return slices.Contains(ids, e.ID) })
	unknown := keepIf(ids, func(id string) bool {
		return !slices.ContainsFunc(known, func(e effortOption) bool { return e.ID == id })
	})
	extra := mapSlice(unknown, func(id string) effortOption { return effortOption{ID: id, Label: id} })
	return append(ordered, extra...)
}

// stripEffortSuffix removes a trailing "(Effort)" from a display name when
// it names one of the family's effort levels.
func stripEffortSuffix(name, fallback string, effortIDs []string, known []effortOption) string {
	m := trailingParenRe.FindStringSubmatch(name)
	if m == nil {
		return displayLabel(name, fallback)
	}
	inside := strings.TrimSpace(m[1])
	isEffort := slices.ContainsFunc(effortIDs, func(id string) bool {
		return strings.EqualFold(id, inside)
	}) || slices.ContainsFunc(known, func(e effortOption) bool {
		return strings.EqualFold(e.Label, inside)
	})
	if !isEffort {
		return displayLabel(name, fallback)
	}
	return displayLabel(strings.TrimSpace(trailingParenRe.ReplaceAllString(name, "")), fallback)
}

func displayLabel(name, fallback string) string {
	if strings.TrimSpace(name) == "" {
		return fallback
	}
	return strings.TrimSpace(name)
}

func isValidID(s string) bool { return modelIDPattern.MatchString(s) }

// ---- small helpers ----

func mapSlice[T, U any](in []T, f func(T) U) []U {
	out := make([]U, 0, len(in))
	for _, v := range in {
		out = append(out, f(v))
	}
	return out
}

// keepIf returns a new slice of the elements for which keep is true.
// Never nil, so it encodes as [] rather than null.
func keepIf[T any](in []T, keep func(T) bool) []T {
	return slices.DeleteFunc(append(make([]T, 0, len(in)), in...), func(v T) bool { return !keep(v) })
}

func uniqueInOrder(in []string) []string {
	seen := map[string]bool{}
	return keepIf(in, func(s string) bool {
		if seen[s] {
			return false
		}
		seen[s] = true
		return true
	})
}

// present turns what an adapter reported into what the UI shows, so that the
// UI needs no provider-specific rules. IDs are left exactly as reported: they
// are what the run hands back to the adapter.
func present(resp catalogResponse) catalogResponse {
	if resp.EffortLabel == "" {
		resp.EffortLabel = "Effort"
	}
	resp.Models = mapSlice(resp.Models, func(m modelOption) modelOption {
		// OpenCode names models "Vendor / Model".
		if vendor, name, ok := strings.Cut(m.Label, " / "); ok {
			m.Vendor, m.Label = vendor, name
		}
		// "default" means no override, which the UI already offers.
		listed := keepIf(m.Efforts, func(e effortOption) bool { return e.ID != "default" })
		m.Efforts = mapSlice(listed, func(e effortOption) effortOption {
			return effortOption{ID: e.ID, Label: effortName(e)}
		})
		if m.DefaultEffort == "default" {
			m.DefaultEffort = ""
		}
		return m
	})
	return resp
}

// effortName capitalizes bare ids, which some adapters send as labels.
func effortName(e effortOption) string {
	switch {
	case e.ID == "xhigh":
		return "Extra High"
	case e.Label == "" || e.Label == e.ID:
		return strings.ToUpper(e.ID[:1]) + e.ID[1:]
	default:
		return e.Label
	}
}
