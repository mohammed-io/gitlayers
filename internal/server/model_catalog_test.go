package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Fixtures shaped like real `session/new` results (trimmed).

const agySessionFixture = `{"sessionId":"s","models":{"availableModels":[
{"modelId":"gemini-helium-high","name":"Gemini Helium (High)"},
{"modelId":"gemini-helium-low","name":"Gemini Helium (Low)"},
{"modelId":"gemini-helium-xhigh","name":"Gemini Helium (XHigh)"},
{"modelId":"gemini-4-hydrogen-medium","name":"Gemini Hydrogen (Medium)"},
{"modelId":"bad id;rm","name":"Injected"}],"currentModelId":"gemini-helium-high"},
"configOptions":[
{"id":"model","name":"Model","category":"model","type":"select","currentValue":"gemini-helium","options":[{"value":"gemini-helium","name":"Gemini Helium"}]},
{"id":"thought_level","name":"Thinking Level","category":"thought_level","type":"select","currentValue":"high","options":[{"value":"low","name":"Low"},{"value":"medium","name":"Medium"},{"value":"high","name":"High"},{"value":"xhigh","name":"Extra"}]}]}`

const codexSessionFixture = `{"sessionId":"s","models":{"availableModels":[
{"modelId":"gpt-6.3-astra[low]","name":"6.3 Astra (low)"},
{"modelId":"gpt-6.3-astra[high]","name":"6.3 Astra (high)"},
{"modelId":"gpt-6-luna[medium]","name":"6 Luna (medium)"}],"currentModelId":"gpt-6-luna[medium]"},
"configOptions":[
{"id":"model","name":"Model","category":"model","type":"select","currentValue":"gpt-6-luna","options":[]},
{"id":"reasoning_effort","name":"Reasoning effort","category":"thought_level","type":"select","currentValue":"medium","options":[{"value":"low","name":"Low"},{"value":"medium","name":"Medium"},{"value":"high","name":"High"}]}]}`

const opencodeSessionFixture = `{"sessionId":"s","configOptions":[
{"id":"model","name":"Model","category":"model","type":"select","currentValue":"claude-agent/sonnet","options":[
{"value":"cerebras/gpt-oss-120b","name":"Cerebras / GPT OSS 120B"},
{"value":"claude-agent/sonnet","name":"Claude Agent / Claude Sonnet 5.6"},
{"value":"evil;rm -rf","name":"Bad"}]},
{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":"default","options":[{"value":"low","name":"Low"},{"value":"max","name":"Max"},{"value":"default","name":"Default"}]}]}`

func mustSession(t *testing.T, raw string) acpSessionResult {
	t.Helper()
	var res acpSessionResult
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	return res
}

func TestBuildCatalogAgyGroupsEffortIDsAndDropsInvalid(t *testing.T) {
	got := buildCatalog(acpSpecs["agy"], mustSession(t, agySessionFixture), nil)

	want := catalogResponse{
		EffortLabel: "Thinking Level",
		Source:      "discovered",
		Models: []modelOption{
			{
				ID: "gemini-helium", Label: "Gemini Helium",
				Efforts: []effortOption{
					{ID: "low", Label: "Low"}, {ID: "high", Label: "High"}, {ID: "xhigh", Label: "Extra"},
				},
				DefaultEffort: "high",
			},
			{
				ID: "gemini-4-hydrogen", Label: "Gemini Hydrogen",
				Efforts:       []effortOption{{ID: "medium", Label: "Medium"}},
				DefaultEffort: "",
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("agy catalog mismatch:\n got %+v\nwant %+v", got, want)
	}
}

func TestBuildCatalogCodexBracketEfforts(t *testing.T) {
	got := buildCatalog(acpSpecs["codex"], mustSession(t, codexSessionFixture), nil)

	if got.EffortLabel != "Reasoning effort" {
		t.Fatalf("effortLabel = %q", got.EffortLabel)
	}
	if len(got.Models) != 2 {
		t.Fatalf("models = %+v, want 2 families", got.Models)
	}
	astra := got.Models[0]
	if astra.ID != "gpt-6.3-astra" || astra.Label != "6.3 Astra" {
		t.Fatalf("astra = %+v", astra)
	}
	if ids := effortIDs(astra.Efforts); !reflect.DeepEqual(ids, []string{"low", "high"}) {
		t.Fatalf("astra efforts = %v", ids)
	}
	if astra.DefaultEffort != "" {
		t.Fatalf("non-current family must not get a default, got %q", astra.DefaultEffort)
	}
	luna := got.Models[1]
	if luna.DefaultEffort != "medium" || luna.Label != "6 Luna" {
		t.Fatalf("current family = %+v, want default medium", luna)
	}
}

func TestBuildCatalogOpencodeEffortOnlyForCurrentModel(t *testing.T) {
	got := buildCatalog(acpSpecs["opencode"], mustSession(t, opencodeSessionFixture), nil)

	if got.EffortLabel != "Variant" {
		t.Fatalf("effortLabel = %q, want Variant", got.EffortLabel)
	}
	ids := make([]string, 0, len(got.Models))
	for _, m := range got.Models {
		ids = append(ids, m.ID)
	}
	if !reflect.DeepEqual(ids, []string{"cerebras/gpt-oss-120b", "claude-agent/sonnet"}) {
		t.Fatalf("model ids = %v (invalid id must be dropped)", ids)
	}
	if got.Models[0].Efforts == nil || len(got.Models[0].Efforts) != 0 {
		t.Fatalf("non-current model efforts = %#v, want empty non-nil", got.Models[0].Efforts)
	}
	current := got.Models[1]
	if current.DefaultEffort != "default" || effortIDs(current.Efforts)[1] != "max" {
		t.Fatalf("current model = %+v", current)
	}
}

func TestBuildCatalogEmptyEncodesAsArray(t *testing.T) {
	raw, err := json.Marshal(buildCatalog(acpSpecs["agy"], acpSessionResult{}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"models":[]`) {
		t.Fatalf("models must encode as [], got %s", raw)
	}
}

func TestCatalogCacheTTLAndRefresh(t *testing.T) {
	now := time.Unix(0, 0)
	c := newCatalogCache(5 * time.Minute)
	c.now = func() time.Time { return now }
	calls := 0
	load := func() catalogResponse {
		calls++
		return catalogResponse{Source: "discovered"}
	}

	c.get("p", false, load)
	c.get("p", false, load)
	if calls != 1 {
		t.Fatalf("within TTL: loads = %d, want 1", calls)
	}
	c.get("p", true, load)
	if calls != 2 {
		t.Fatalf("refresh must bypass cache: loads = %d, want 2", calls)
	}
	now = now.Add(5 * time.Minute)
	c.get("p", false, load)
	if calls != 3 {
		t.Fatalf("after TTL: loads = %d, want 3", calls)
	}
}

// writeFakeACP writes an executable named bin that answers initialize and
// session/new with the given result JSON, and nothing else.
func writeFakeACP(t *testing.T, dir, bin, result string) {
	t.Helper()
	result = strings.ReplaceAll(result, "\n", "") // one JSON-RPC message per line
	script := "#!/bin/sh\n" +
		"while IFS= read -r line; do\n" +
		"  case \"$line\" in\n" +
		"    *'\"method\":\"initialize\"'*) printf '%s\\n' '{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}' ;;\n" +
		"    *'\"method\":\"session/new\"'*) printf '%s\\n' '{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":" + result + "}' ;;\n" +
		"  esac\n" +
		"done\n"
	if err := os.WriteFile(filepath.Join(dir, bin), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func getCatalog(t *testing.T, provider, query string) (int, catalogResponse) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/settings/models/"+provider+query, nil)
	req.SetPathValue("provider", provider)
	rec := httptest.NewRecorder()
	(&Server{}).modelCatalog(rec, req)
	var body catalogResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode %q: %v", rec.Body.String(), err)
		}
		if strings.Contains(rec.Body.String(), `"models":null`) {
			t.Fatalf("models must never be null: %s", rec.Body.String())
		}
	}
	return rec.Code, body
}

func TestModelCatalogHandlerDiscoversFromFakeAdapters(t *testing.T) {
	dir := t.TempDir()
	writeFakeACP(t, dir, "agy", agySessionFixture)
	writeFakeACP(t, dir, "codex-acp", codexSessionFixture)
	writeFakeOpencodeVariants(t, dir, map[string]string{})
	t.Setenv("PATH", dir)

	code, agy := getCatalog(t, "agy", "?refresh=1")
	if code != http.StatusOK || agy.Source != "discovered" || len(agy.Models) != 2 {
		t.Fatalf("agy: code=%d resp=%+v", code, agy)
	}
	if _, codex := getCatalog(t, "codex", "?refresh=1"); codex.Source != "discovered" || codex.Models[0].ID != "gpt-6.3-astra" {
		t.Fatalf("codex: %+v", codex)
	}
	if _, oc := getCatalog(t, "opencode", "?refresh=1"); oc.Source != "discovered" || oc.EffortLabel != "Variant" {
		t.Fatalf("opencode: %+v", oc)
	}
}

func TestModelCatalogMissingAdapterIsUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	code, got := getCatalog(t, "claude", "?refresh=1")
	if code != http.StatusOK || got.Source != "unavailable" || got.Note != "claude-agent-acp not on PATH" {
		t.Fatalf("code=%d resp=%+v", code, got)
	}
	if got.Models == nil || len(got.Models) != 0 {
		t.Fatalf("models = %#v, want empty non-nil", got.Models)
	}
}

func TestModelCatalogAdapterWithNoModelsIsUnavailable(t *testing.T) {
	dir := t.TempDir()
	writeFakeACP(t, dir, "codex-acp", `{"sessionId":"s","configOptions":[]}`)
	t.Setenv("PATH", dir)
	_, got := getCatalog(t, "codex", "?refresh=1")
	if got.Source != "unavailable" || got.Note != "codex-acp reported no models" {
		t.Fatalf("resp = %+v", got)
	}
}

func TestModelCatalogHungAdapterTimesOut(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nexec /bin/sleep 30\n" // PATH is the temp dir here, so use an absolute path
	if err := os.WriteFile(filepath.Join(dir, "codex-acp"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	prev := acpProbeTimeout
	acpProbeTimeout = 300 * time.Millisecond
	t.Cleanup(func() { acpProbeTimeout = prev })

	_, got := getCatalog(t, "codex", "?refresh=1")
	if got.Source != "unavailable" || got.Note != "codex-acp ACP probe timed out" {
		t.Fatalf("resp = %+v", got)
	}
}

func TestModelCatalogUnknownProviderIsNotFound(t *testing.T) {
	if code, _ := getCatalog(t, "nope", ""); code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404", code)
	}
}

func effortIDs(efforts []effortOption) []string {
	ids := make([]string, 0, len(efforts))
	for _, e := range efforts {
		ids = append(ids, e.ID)
	}
	return ids
}

// variantsSessionFixture: four valid models. Only the first two switch
// successfully with an effort option; "broken" errors and "noeffort"
// answers without an effort option.
const variantsSessionFixture = `{"sessionId":"s","configOptions":[
{"id":"model","name":"Model","category":"model","type":"select","currentValue":"claude-agent/sonnet","options":[
{"value":"cerebras/gpt-oss-120b","name":"Cerebras / GPT OSS 120B"},
{"value":"claude-agent/sonnet","name":"Claude Agent / Claude Sonnet 5.6"},
{"value":"claude-agent/broken","name":"Broken"},
{"value":"claude-agent/noeffort","name":"No effort"}]},
{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":"default","options":[{"value":"default","name":"Default"}]}]}`

// writeFakeOpencodeVariants answers set_config_option per model: a
// configOptions result for models in replies, an error for anything else.
// Each reply must be a single JSON line.
func writeFakeOpencodeVariants(t *testing.T, dir string, replies map[string]string) {
	t.Helper()
	cases := ""
	for model, reply := range replies {
		cases += "        *'\"value\":\"" + model + "\"'*) printf '{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":" + reply + "}\\n' \"$id\" ;;\n"
	}
	script := "#!/bin/sh\n" +
		"while IFS= read -r line; do\n" +
		"  case \"$line\" in\n" +
		"    *'\"method\":\"initialize\"'*) printf '%s\\n' '{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}' ;;\n" +
		"    *'\"method\":\"session/new\"'*) printf '%s\\n' '{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":" + strings.ReplaceAll(variantsSessionFixture, "\n", "") + "}' ;;\n" +
		"    *'\"method\":\"session/set_config_option\"'*)\n" +
		"      id=${line#*'\"id\":'}; id=${id%%,*}\n" +
		"      case \"$line\" in\n" + cases +
		"        *) printf '{\"jsonrpc\":\"2.0\",\"id\":%s,\"error\":{\"code\":-1,\"message\":\"no\"}}\\n' \"$id\" ;;\n" +
		"      esac ;;\n" +
		"  esac\n" +
		"done\n"
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestModelCatalogOpencodeVariantsForEveryModel(t *testing.T) {
	dir := t.TempDir()
	writeFakeOpencodeVariants(t, dir, map[string]string{
		"cerebras/gpt-oss-120b": `{"configOptions":[{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":"default","options":[{"value":"low","name":"Low"},{"value":"medium","name":"Medium"},{"value":"high","name":"High"},{"value":"default","name":"Default"}]}]}`,
		"claude-agent/sonnet":   `{"configOptions":[{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":"default","options":[{"value":"low","name":"Low"},{"value":"max","name":"Max"},{"value":"default","name":"Default"}]}]}`,
		"claude-agent/noeffort": `{"configOptions":[]}`,
	})
	t.Setenv("PATH", dir)

	code, got := getCatalog(t, "opencode", "?refresh=1")
	if code != http.StatusOK || got.Source != "discovered" || got.EffortLabel != "Variant" {
		t.Fatalf("code=%d resp=%+v", code, got)
	}
	byID := map[string]modelOption{}
	for _, m := range got.Models {
		byID[m.ID] = m
	}
	gpt := byID["cerebras/gpt-oss-120b"]
	if !reflect.DeepEqual(effortIDs(gpt.Efforts), []string{"low", "medium", "high"}) || gpt.DefaultEffort != "" || gpt.Vendor != "Cerebras" {
		t.Fatalf("gpt-oss variants = %+v", gpt)
	}
	sonnet := byID["claude-agent/sonnet"]
	if !reflect.DeepEqual(effortIDs(sonnet.Efforts), []string{"low", "max"}) || sonnet.DefaultEffort != "" {
		t.Fatalf("sonnet variants = %+v", sonnet)
	}
	for _, id := range []string{"claude-agent/broken", "claude-agent/noeffort"} {
		if m := byID[id]; m.Efforts == nil || len(m.Efforts) != 0 || m.DefaultEffort != "" {
			t.Fatalf("%s must have empty variants, got %+v", id, m)
		}
	}
	if !strings.Contains(got.Note, "2 of 4 models") {
		t.Fatalf("note = %q, want partial-read note", got.Note)
	}
}

// A variant switch that never answers must stop the pass at the call
// timeout, not wait out the whole probe budget.
func TestEffortPerModelStopsOnUnresponsiveAdapter(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"while IFS= read -r line; do\n" +
		"  case \"$line\" in\n" +
		"    *'\"method\":\"initialize\"'*) printf '%s\\n' '{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}' ;;\n" +
		"    *'\"method\":\"session/new\"'*) printf '%s\\n' '{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":" + strings.ReplaceAll(variantsSessionFixture, "\n", "") + "}' ;;\n" +
		"  esac\n" +
		"done\n"
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	prevCall, prevProbe := acpCallTimeout, acpProbeTimeout
	// Per-call budget covers the handshake too, so keep it above shell startup.
	acpCallTimeout, acpProbeTimeout = time.Second, 30*time.Second
	t.Cleanup(func() { acpCallTimeout, acpProbeTimeout = prevCall, prevProbe })

	start := time.Now()
	got := fetchProviderCatalog(context.Background(), "opencode")
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("pass took %v, want it to stop at the first call timeout", elapsed)
	}
	if got.Source != "discovered" || got.Note == "" {
		t.Fatalf("resp = %+v, want discovered with partial note", got)
	}
}

func TestModelCatalogOpencodeDeadlineBeforeSessionIsUnavailable(t *testing.T) {
	dir := t.TempDir()
	writeFakeOpencodeVariants(t, dir, map[string]string{
		"cerebras/gpt-oss-120b": `{"configOptions":[{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":"default","options":[{"value":"default","name":"Default"}]}]}`,
	})
	t.Setenv("PATH", dir)
	prev := acpSpecs["opencode"]
	spec := prev
	spec.timeout = 1 // nanosecond: the deadline passes before the first switch
	acpSpecs["opencode"] = spec
	t.Cleanup(func() { acpSpecs["opencode"] = prev })

	got := fetchProviderCatalog(context.Background(), "opencode")
	if got.Source != "unavailable" || got.Note != "opencode ACP probe timed out" {
		t.Fatalf("resp = %+v", got)
	}
	if got.EffortLabel != "" || len(got.Models) != 0 {
		t.Fatalf("unavailable must carry no models or label: %+v", got)
	}
}
