// @ts-nocheck -- run with `node --test src/lib/model-settings.test.ts`
import { test, afterEach } from "node:test";
import assert from "node:assert/strict";
import {
  DEFAULT_MODEL_SETTINGS,
  STEP_IDS,
  fetchModelCatalog,
  fetchModelSettings,
  filterCatalog,
  normalizeCatalog,
  normalizeModelSettings,
  resolve,
  runsDependencyCheck,
  sameSettings,
  saveModelSettings,
  toPayload,
  validateModelSettings,
  writesForEngineer,
  type ModelSettings,
} from "./model-settings.ts";

const withSettings = (patch: (s: ModelSettings) => void): ModelSettings => {
  const next = structuredClone(DEFAULT_MODEL_SETTINGS);
  patch(next);
  return next;
};

const originalFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = originalFetch;
});

const stubFetch = (handler: (url: string, init?: RequestInit) => Response | Promise<Response>) => {
  const calls: { url: string; init?: RequestInit }[] = [];
  globalThis.fetch = (async (input: string | URL | Request, init?: RequestInit) => {
    const url = String(input);
    calls.push({ url, init });
    return handler(url, init);
  }) as typeof fetch;
  return calls;
};

// ---------- resolve: model precedence ----------

test("model: explicit step beats provider step, provider default and global default", () => {
  const settings = withSettings((s) => {
    s.defaultModel = "global";
    s.providers.opencode.model = "provider-default";
    s.providers.opencode.steps.review.model = "provider-step";
    s.steps.review.model = "step";
  });
  const r = resolve(settings, "review");
  assert.equal(r.model, "step");
  assert.equal(r.from.model, "step");
});

test("model: provider step beats provider default", () => {
  const settings = withSettings((s) => {
    s.providers.opencode.model = "provider-default";
    s.providers.opencode.steps.review.model = "provider-step";
  });
  assert.deepEqual(resolve(settings, "review").from.model, "provider-step");
  assert.equal(resolve(settings, "review").model, "provider-step");
});

test("model: provider default beats global default", () => {
  const settings = withSettings((s) => {
    s.defaultModel = "global";
    s.providers.opencode.model = "provider-default";
  });
  assert.deepEqual(
    { model: resolve(settings, "layers").model, from: resolve(settings, "layers").from.model },
    { model: "provider-default", from: "provider-default" },
  );
});

test("model: global default applies to the default provider", () => {
  const settings = withSettings((s) => {
    s.defaultModel = "global";
  });
  assert.deepEqual(resolve(settings, "describe"), {
    provider: "opencode",
    model: "global",
    effort: "",
    from: { provider: "default", model: "global-default", effort: "none" },
  });
});

test("model: nothing set resolves to the CLI default", () => {
  assert.deepEqual(resolve(DEFAULT_MODEL_SETTINGS, "diagrams"), {
    provider: "opencode",
    model: "",
    effort: "",
    from: { provider: "default", model: "none", effort: "none" },
  });
});

test("model: whitespace-only values count as unset", () => {
  const settings = withSettings((s) => {
    s.steps.layers.model = "   ";
    s.providers.opencode.steps.layers.model = " ";
    s.defaultModel = "global";
  });
  assert.equal(resolve(settings, "layers").from.model, "global-default");
});

// ---------- resolve: effort precedence ----------

test("effort: explicit step beats provider step, provider default and global default", () => {
  const settings = withSettings((s) => {
    s.defaultEffort = "low";
    s.providers.opencode.effort = "medium";
    s.providers.opencode.steps.security.effort = "high";
    s.steps.security.effort = "max";
  });
  const r = resolve(settings, "security");
  assert.equal(r.effort, "max");
  assert.equal(r.from.effort, "step");
});

test("effort: falls through provider step, provider default, then global default", () => {
  const onlyProviderStep = withSettings((s) => {
    s.providers.opencode.steps.review.effort = "high";
  });
  assert.deepEqual(
    [resolve(onlyProviderStep, "review").effort, resolve(onlyProviderStep, "review").from.effort],
    ["high", "provider-step"],
  );

  const onlyProviderDefault = withSettings((s) => {
    s.defaultEffort = "low";
    s.providers.opencode.effort = "medium";
  });
  assert.deepEqual(
    [resolve(onlyProviderDefault, "review").effort, resolve(onlyProviderDefault, "review").from.effort],
    ["medium", "provider-default"],
  );

  const onlyGlobal = withSettings((s) => {
    s.defaultEffort = "low";
  });
  assert.deepEqual(
    [resolve(onlyGlobal, "review").effort, resolve(onlyGlobal, "review").from.effort],
    ["low", "global-default"],
  );
});

// ---------- resolve: global applicability ----------

test("global model and effort are skipped when the step runs on another provider", () => {
  const settings = withSettings((s) => {
    s.defaultProvider = "opencode";
    s.defaultModel = "global-model";
    s.defaultEffort = "global-effort";
    s.steps.security = { provider: "claude", model: "", effort: "" };
  });
  const r = resolve(settings, "security");
  assert.equal(r.provider, "claude");
  assert.equal(r.model, "");
  assert.equal(r.effort, "");
  assert.deepEqual(r.from, { provider: "step", model: "none", effort: "none" });
});

test("another provider still uses its own provider defaults", () => {
  const settings = withSettings((s) => {
    s.defaultModel = "global-model";
    s.providers.claude.model = "claude-default";
    s.providers.claude.effort = "high";
    s.steps.security.provider = "claude";
  });
  const r = resolve(settings, "security");
  assert.deepEqual(
    { model: r.model, effort: r.effort, from: r.from },
    { model: "claude-default", effort: "high", from: { provider: "step", model: "provider-default", effort: "provider-default" } },
  );
});

test("global model and effort apply when defaultProvider is empty", () => {
  const settings = withSettings((s) => {
    s.defaultProvider = "";
    s.defaultModel = "global-model";
    s.defaultEffort = "global-effort";
    s.steps.review.provider = "codex";
  });
  const r = resolve(settings, "review");
  assert.equal(r.provider, "codex");
  assert.equal(r.model, "global-model");
  assert.equal(r.effort, "global-effort");
  assert.equal(r.from.provider, "step");
});

test("with no default provider and no step provider, the provider tier is none", () => {
  const settings = withSettings((s) => {
    s.defaultProvider = "";
  });
  assert.deepEqual(resolve(settings, "layers").from.provider, "none");
});

test("step provider wins over the default provider for the step's provider tier", () => {
  const settings = withSettings((s) => {
    s.steps.describe.provider = "codex";
  });
  assert.deepEqual(resolve(settings, "describe").from.provider, "step");
  assert.equal(resolve(settings, "describe").provider, "codex");
});

// ---------- normalize / payload / validation ----------

test("normalize fills missing fields, keeps effort, and drops unknown providers", () => {
  const settings = normalizeModelSettings({
    defaultProvider: "codex",
    defaultEffort: "high",
    steps: { review: { provider: "claude", model: "opus", effort: "max" }, unknown: { model: "x" } },
    providers: { codex: { model: "gpt", effort: "low", steps: { layers: { model: "m", effort: "e" } } }, nope: {} },
  });
  assert.equal(settings.defaultProvider, "codex");
  assert.equal(settings.defaultEffort, "high");
  assert.deepEqual(settings.steps.review, { provider: "claude", model: "opus", effort: "max" });
  assert.deepEqual(settings.steps.layers, { provider: "", model: "", effort: "" });
  assert.deepEqual(settings.providers.codex.steps.layers, { model: "m", effort: "e" });
  assert.equal(settings.providers.codex.effort, "low");
  assert.equal("nope" in settings.providers, false);
});

test("normalize falls back to opencode and ignores non-object input", () => {
  const settings = normalizeModelSettings(null);
  assert.equal(settings.defaultProvider, "opencode");
  assert.deepEqual(settings.steps.review, { provider: "", model: "", effort: "" });
});

test("normalize ignores non-string values", () => {
  const settings = normalizeModelSettings({ defaultModel: 42, defaultEffort: null, steps: { layers: { effort: ["x"] } } });
  assert.equal(settings.defaultModel, "");
  assert.equal(settings.defaultEffort, "");
  assert.equal(settings.steps.layers.effort, "");
});

test("validation accepts the defaults and flags bad providers and long values", () => {
  assert.deepEqual(validateModelSettings(DEFAULT_MODEL_SETTINGS), []);

  const bad = withSettings((s) => {
    s.defaultProvider = "gemini";
    s.steps.review = { provider: "bogus", model: "x".repeat(201), effort: "y".repeat(201) };
    s.providers.codex.steps.diagrams.effort = "z".repeat(201);
  });
  const errors = validateModelSettings(bad);
  assert.ok(errors.includes("Default provider is not a supported provider."));
  assert.ok(errors.includes("Review provider is not a supported provider."));
  assert.ok(errors.includes("Review model must be 200 characters or fewer."));
  assert.ok(errors.includes("Review effort must be 200 characters or fewer."));
  assert.ok(errors.includes("Codex Diagrams effort must be 200 characters or fewer."));
});

test("payload trims model and effort values and keeps a stable key order", () => {
  const settings = withSettings((s) => {
    s.defaultModel = "  gpt-5  ";
    s.defaultEffort = " high ";
    s.providers.claude.steps.review = { model: " opus ", effort: " max " };
  });
  const payload = toPayload(settings);
  assert.equal(payload.defaultModel, "gpt-5");
  assert.equal(payload.defaultEffort, "high");
  assert.deepEqual(payload.providers.claude.steps.review, { model: "opus", effort: "max" });
  assert.deepEqual(Object.keys(payload), ["defaultProvider", "defaultModel", "defaultEffort", "steps", "providers"]);
});

test("sameSettings ignores surrounding whitespace only", () => {
  const a = withSettings((s) => {
    s.defaultEffort = "high";
  });
  const b = withSettings((s) => {
    s.defaultEffort = " high ";
  });
  assert.equal(sameSettings(a, b), true);
  assert.equal(sameSettings(a, DEFAULT_MODEL_SETTINGS), false);
});

// ---------- catalog ----------

test("normalizeCatalog reads models with efforts and fills labels and defaults", () => {
  const catalog = normalizeCatalog({
    models: [
      { id: "gpt-5", label: "GPT-5", efforts: [{ id: "low", label: "Low" }, { id: "high" }], defaultEffort: "low" },
      { id: "mini" },
      { id: "gpt-5" },
      { label: "no id" },
    ],
    effortLabel: "Reasoning",
    source: "codex debug",
    note: "cached",
  });
  assert.deepEqual(catalog.models, [
    { id: "gpt-5", label: "GPT-5", vendor: "", efforts: [{ id: "low", label: "Low" }, { id: "high", label: "high" }], defaultEffort: "low" },
    { id: "mini", label: "mini", vendor: "", efforts: [], defaultEffort: "" },
  ]);
  assert.equal(catalog.effortLabel, "Reasoning");
  assert.equal(catalog.source, "codex debug");
  assert.equal(catalog.note, "cached");
});

test("normalizeCatalog defaults for an empty response", () => {
  assert.deepEqual(normalizeCatalog({}), { models: [], effortLabel: "Effort", source: "", note: "" });
});

test("filterCatalog matches id or label case-insensitively", () => {
  const models = normalizeCatalog({ models: [{ id: "gpt-5", label: "Flagship" }, { id: "claude-opus" }] }).models;
  assert.deepEqual(filterCatalog(models, "FLAG").map((m) => m.id), ["gpt-5"]);
  assert.deepEqual(filterCatalog(models, " opus ").map((m) => m.id), ["claude-opus"]);
  assert.equal(filterCatalog(models, "").length, 2);
});

// ---------- HTTP ----------

test("fetchModelSettings reads GET /api/settings/models and normalizes", async () => {
  const calls = stubFetch(() => Response.json({ defaultProvider: "claude", defaultModel: "opus", defaultEffort: "max" }));
  const settings = await fetchModelSettings();
  assert.equal(calls[0].url, "/api/settings/models");
  assert.equal(settings.defaultProvider, "claude");
  assert.equal(settings.defaultEffort, "max");
});

test("saveModelSettings sends a trimmed PUT body including effort and returns the saved settings", async () => {
  const draft = withSettings((s) => {
    s.defaultModel = " opus ";
    s.steps.review.effort = " high ";
  });
  const calls = stubFetch((_url, init) => Response.json(JSON.parse(String(init?.body))));
  const saved = await saveModelSettings(draft);
  assert.equal(calls[0].init?.method, "PUT");
  assert.equal(calls[0].url, "/api/settings/models");
  assert.deepEqual(JSON.parse(String(calls[0].init?.body)).steps.review, { provider: "", model: "", effort: "high" });
  assert.equal(saved.defaultModel, "opus");
  assert.equal(saved.steps.review.effort, "high");
});

test("saveModelSettings surfaces the server's error message", async () => {
  stubFetch(() => Response.json({ error: "defaultProvider must be one of agy, opencode" }, { status: 400 }));
  await assert.rejects(saveModelSettings(DEFAULT_MODEL_SETTINGS), /defaultProvider must be one of/);
});

test("errors without a JSON body fall back to the status text", async () => {
  stubFetch(() => new Response("boom", { status: 500 }));
  await assert.rejects(fetchModelSettings(), /boom/);
});

test("fetchModelCatalog reads GET /api/settings/models/{provider}", async () => {
  const calls = stubFetch(() => Response.json({ models: [{ id: "gpt-5" }] }));
  const catalog = await fetchModelCatalog("codex");
  assert.equal(calls[0].url, "/api/settings/models/codex");
  assert.deepEqual(catalog.models.map((m) => m.id), ["gpt-5"]);
});

test("fetchModelCatalog with refresh requests ?refresh=1", async () => {
  const calls = stubFetch(() => Response.json({ models: [] }));
  await fetchModelCatalog("claude", { refresh: true });
  assert.equal(calls[0].url, "/api/settings/models/claude?refresh=1");
});

test("a disabled step survives loading and saving", () => {
  const loaded = normalizeModelSettings({ steps: { review: { disabled: true } } });
  assert.equal(toPayload(loaded).steps.review.disabled, true);
  assert.equal(toPayload(loaded).steps.security.disabled, undefined);
});

test("explain-for-a-new-engineer: defaults per step, and a choice survives loading and saving", () => {
  assert.deepEqual(
    STEP_IDS.map((s) => writesForEngineer(DEFAULT_MODEL_SETTINGS, s)),
    [true, true, false, false, true],
  );
  const loaded = normalizeModelSettings({ steps: { security: { forEngineer: true }, layers: { forEngineer: false } } });
  const sent = toPayload(loaded).steps;
  assert.equal(sent.security.forEngineer, true);
  assert.equal(sent.layers.forEngineer, false);
  assert.equal("forEngineer" in sent.review, false);
});

test("the dependency check switch survives loading and saving", () => {
  const loaded = normalizeModelSettings({ steps: { deps: { disabled: true } } });
  const sent = toPayload(loaded).steps as Record<string, { disabled?: boolean }>;
  assert.equal(sent.deps?.disabled, true);
});

test("dependency check: runs only with the security review on, and keeps its own choice", () => {
  assert.equal(runsDependencyCheck(DEFAULT_MODEL_SETTINGS), true);
  const securityOff = withSettings((s) => {
    s.steps.security.disabled = true;
  });
  assert.equal(runsDependencyCheck(securityOff), false);
  assert.equal(securityOff.depsDisabled, undefined);
  assert.equal(runsDependencyCheck(withSettings((s) => { s.depsDisabled = true; })), false);
});
