/**
 * Model settings: global default provider/model/effort, per-step overrides,
 * and per-provider defaults. Pure helpers and react-query hooks; no UI here.
 *
 * Precedence per field (model, effort), first non-empty wins:
 *   explicit step > provider step > provider default > global default
 * The global model and effort only apply when the resolved provider equals
 * defaultProvider, or when defaultProvider is empty.
 */
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

export const PROVIDER_IDS = ["agy", "opencode", "codex", "claude"] as const;
export const STEP_IDS = ["layers", "describe", "security", "review", "diagrams"] as const;

export type ProviderID = (typeof PROVIDER_IDS)[number];
export type StepID = (typeof STEP_IDS)[number];

export type StepChoice = { provider: string; model: string; effort: string; disabled?: boolean; forEngineer?: boolean };
export type ProviderStepChoice = { model: string; effort: string };
export type ProviderSettings = {
  model: string;
  effort: string;
  steps: Record<StepID, ProviderStepChoice>;
};

export type ModelSettings = {
  defaultProvider: string;
  defaultModel: string;
  defaultEffort: string;
  steps: Record<StepID, StepChoice>;
  /** The dependency check runs no model, so it only has an on/off switch. */
  depsDisabled?: boolean;
  providers: Record<ProviderID, ProviderSettings>;
};

/** Which tier supplied a model or effort value. */
export type ValueTier = "step" | "provider-step" | "provider-default" | "global-default" | "none";
/** Which tier supplied the provider: the step's own, the global default, or nothing. */
export type ProviderTier = "step" | "default" | "none";

export type ResolvedStep = {
  provider: string;
  model: string;
  effort: string;
  from: { provider: ProviderTier; model: ValueTier; effort: ValueTier };
};

export type CatalogEffort = { id: string; label: string };
export type CatalogModel = {
  id: string;
  label: string;
  vendor: string;
  efforts: CatalogEffort[];
  defaultEffort: string;
};
export type ModelCatalog = {
  models: CatalogModel[];
  effortLabel: string;
  source: string;
  note: string;
};

export const PROVIDER_LABELS: Record<ProviderID, string> = {
  agy: "Antigravity",
  opencode: "OpenCode",
  codex: "Codex",
  claude: "Claude Code",
};

/** The dependency check is part of the security review and needs it on. */
export function runsDependencyCheck(settings: ModelSettings): boolean {
  return !settings.depsDisabled && !settings.steps.security.disabled;
}

export const STEP_LABELS: Record<StepID, { label: string; hint: string }> = {
  layers: { label: "Layers", hint: "Groups changes by business capability" },
  describe: { label: "Describe", hint: "Explains each hunk" },
  security: { label: "Security", hint: "Flags sensitive behavior" },
  review: { label: "Review", hint: "Reviews the change" },
  diagrams: { label: "Diagrams", hint: "Draws layer diagrams" },
};

/** Steps that explain write for a new engineer unless told otherwise; finding steps do not. Mirrors the server. */
export const engineerByDefault = (step: StepID): boolean => step === "layers" || step === "describe" || step === "diagrams";

export const writesForEngineer = (settings: ModelSettings, step: StepID): boolean =>
  settings.steps[step].forEngineer ?? engineerByDefault(step);

export const VALUE_TIER_LABELS: Record<ValueTier, string> = {
  step: "step override",
  "provider-step": "provider step default",
  "provider-default": "provider default",
  "global-default": "global default",
  none: "CLI default",
};

export const PROVIDER_TIER_LABELS: Record<ProviderTier, string> = {
  step: "step override",
  default: "global default",
  none: "none set",
};

export const MAX_VALUE_LENGTH = 200;

const emptySteps = <T>(make: () => T): Record<StepID, T> =>
  Object.fromEntries(STEP_IDS.map((s) => [s, make()])) as Record<StepID, T>;

export const DEFAULT_MODEL_SETTINGS: ModelSettings = {
  defaultProvider: "opencode",
  defaultModel: "",
  defaultEffort: "",
  steps: emptySteps(() => ({ provider: "", model: "", effort: "" })),
  providers: Object.fromEntries(
    PROVIDER_IDS.map((p) => [p, { model: "", effort: "", steps: emptySteps(() => ({ model: "", effort: "" })) }]),
  ) as Record<ProviderID, ProviderSettings>,
};

export function isProviderID(value: string): value is ProviderID {
  return (PROVIDER_IDS as readonly string[]).includes(value);
}

export function isStepID(value: string): value is StepID {
  return (STEP_IDS as readonly string[]).includes(value);
}

const asString = (value: unknown): string => (typeof value === "string" ? value : "");
const clean = (value: string): string => value.trim();

const record = (value: unknown): Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value) ? (value as Record<string, unknown>) : {};

const normalizeStep = (raw: unknown): StepChoice => {
  const step = record(raw);
  return {
    provider: asString(step.provider),
    model: asString(step.model),
    effort: asString(step.effort),
    ...(step.disabled === true ? { disabled: true } : {}),
    ...(typeof step.forEngineer === "boolean" ? { forEngineer: step.forEngineer } : {}),
  };
};

const normalizeProviderStep = (raw: unknown): ProviderStepChoice => {
  const step = record(raw);
  return { model: asString(step.model), effort: asString(step.effort) };
};

/** Builds a complete settings object from untrusted JSON, filling gaps with defaults. */
export function normalizeModelSettings(raw: unknown): ModelSettings {
  const root = record(raw);
  const rawSteps = record(root.steps);
  const rawProviders = record(root.providers);
  return {
    defaultProvider: asString(root.defaultProvider) || DEFAULT_MODEL_SETTINGS.defaultProvider,
    defaultModel: asString(root.defaultModel),
    defaultEffort: asString(root.defaultEffort),
    steps: Object.fromEntries(STEP_IDS.map((s) => [s, normalizeStep(rawSteps[s])])) as Record<StepID, StepChoice>,
    ...(normalizeStep(rawSteps.deps).disabled ? { depsDisabled: true } : {}),
    providers: Object.fromEntries(
      PROVIDER_IDS.map((p) => {
        const provider = record(rawProviders[p]);
        const steps = record(provider.steps);
        return [
          p,
          {
            model: asString(provider.model),
            effort: asString(provider.effort),
            steps: Object.fromEntries(STEP_IDS.map((s) => [s, normalizeProviderStep(steps[s])])) as Record<
              StepID,
              ProviderStepChoice
            >,
          },
        ];
      }),
    ) as Record<ProviderID, ProviderSettings>,
  };
}

/** Trims every value and fixes key order so equal settings serialize identically. */
export function toPayload(settings: ModelSettings): ModelSettings {
  return {
    defaultProvider: clean(settings.defaultProvider),
    defaultModel: clean(settings.defaultModel),
    defaultEffort: clean(settings.defaultEffort),
    steps: {
      ...(Object.fromEntries(
        STEP_IDS.map((s) => {
          const step = settings.steps[s];
          return [s, { provider: clean(step.provider), model: clean(step.model), effort: clean(step.effort), ...(step.disabled ? { disabled: true } : {}), ...(step.forEngineer === undefined ? {} : { forEngineer: step.forEngineer }) }];
        }),
      ) as Record<StepID, StepChoice>),
      ...(settings.depsDisabled ? { deps: { provider: "", model: "", effort: "", disabled: true } } : {}),
    },
    providers: Object.fromEntries(
      PROVIDER_IDS.map((p) => {
        const provider = settings.providers[p];
        return [
          p,
          {
            model: clean(provider.model),
            effort: clean(provider.effort),
            steps: Object.fromEntries(
              STEP_IDS.map((s) => [s, { model: clean(provider.steps[s].model), effort: clean(provider.steps[s].effort) }]),
            ) as Record<StepID, ProviderStepChoice>,
          },
        ];
      }),
    ) as Record<ProviderID, ProviderSettings>,
  };
}

export function sameSettings(a: ModelSettings, b: ModelSettings): boolean {
  return JSON.stringify(toPayload(a)) === JSON.stringify(toPayload(b));
}

type Candidate<T extends string> = [T, string];

/** First candidate with a non-empty trimmed value, with the tier that supplied it. */
function firstSet<T extends string>(candidates: Candidate<T>[], none: T): { value: string; from: T } {
  const hit = candidates.map(([from, value]) => ({ from, value: clean(value) })).find((c) => c.value !== "");
  return hit ? { value: hit.value, from: hit.from } : { value: "", from: none };
}

/** Resolves provider, model and effort for one step, naming the tier each value came from. */
export function resolve(settings: ModelSettings, step: StepID): ResolvedStep {
  const choice = settings.steps[step];
  const defaultProvider = clean(settings.defaultProvider);
  const stepProvider = clean(choice.provider);
  const provider = stepProvider || defaultProvider;
  const providerTier: ProviderTier = stepProvider ? "step" : defaultProvider ? "default" : "none";
  const config = isProviderID(provider) ? settings.providers[provider] : undefined;
  const globalApplies = defaultProvider === "" || provider === defaultProvider;

  const model = firstSet<ValueTier>(
    [
      ["step", choice.model],
      ["provider-step", config?.steps[step].model ?? ""],
      ["provider-default", config?.model ?? ""],
      ["global-default", globalApplies ? settings.defaultModel : ""],
    ],
    "none",
  );
  const effort = firstSet<ValueTier>(
    [
      ["step", choice.effort],
      ["provider-step", config?.steps[step].effort ?? ""],
      ["provider-default", config?.effort ?? ""],
      ["global-default", globalApplies ? settings.defaultEffort : ""],
    ],
    "none",
  );

  return {
    provider,
    model: model.value,
    effort: effort.value,
    from: { provider: providerTier, model: model.from, effort: effort.from },
  };
}

/** Human-readable problems with the draft. Empty array means it can be saved. */
export function validateModelSettings(settings: ModelSettings): string[] {
  const errors: string[] = [];
  const checkProvider = (value: string, label: string) => {
    if (clean(value) !== "" && !isProviderID(clean(value))) errors.push(`${label} is not a supported provider.`);
  };
  const checkLength = (value: string, label: string) => {
    if (value.length > MAX_VALUE_LENGTH) errors.push(`${label} must be ${MAX_VALUE_LENGTH} characters or fewer.`);
  };
  checkProvider(settings.defaultProvider, "Default provider");
  checkLength(settings.defaultModel, "Default model");
  checkLength(settings.defaultEffort, "Default effort");
  STEP_IDS.forEach((s) => {
    const label = STEP_LABELS[s].label;
    checkProvider(settings.steps[s].provider, `${label} provider`);
    checkLength(settings.steps[s].model, `${label} model`);
    checkLength(settings.steps[s].effort, `${label} effort`);
  });
  PROVIDER_IDS.forEach((p) => {
    const label = PROVIDER_LABELS[p];
    checkLength(settings.providers[p].model, `${label} default model`);
    checkLength(settings.providers[p].effort, `${label} default effort`);
    STEP_IDS.forEach((s) => {
      checkLength(settings.providers[p].steps[s].model, `${label} ${STEP_LABELS[s].label} model`);
      checkLength(settings.providers[p].steps[s].effort, `${label} ${STEP_LABELS[s].label} effort`);
    });
  });
  return errors;
}

/** Parses GET /api/settings/models/{provider} into a catalog with defaults filled in. */
export function normalizeCatalog(raw: unknown): ModelCatalog {
  const root = record(raw);
  const list = Array.isArray(root.models) ? (root.models as unknown[]) : [];
  const models = list
    .map((item): CatalogModel | null => {
      const entry = typeof item === "string" ? { id: item } : record(item);
      const id = clean(asString(entry.id));
      if (id === "") return null;
      const efforts = (Array.isArray(entry.efforts) ? (entry.efforts as unknown[]) : [])
        .map((e) => record(e))
        .map((e) => ({ id: clean(asString(e.id)), label: asString(e.label) || clean(asString(e.id)) }))
        .filter((e) => e.id !== "");
      return {
        id,
        label: asString(entry.label) || id,
        vendor: asString(entry.vendor),
        efforts,
        defaultEffort: clean(asString(entry.defaultEffort)),
      };
    })
    .filter((m): m is CatalogModel => m !== null);
  return {
    models: models.filter((m, index) => models.findIndex((other) => other.id === m.id) === index),
    effortLabel: asString(root.effortLabel) || "Effort",
    source: asString(root.source),
    note: asString(root.note),
  };
}

/** Case-insensitive substring filter on model id or label; empty query returns all. */
export function filterCatalog(models: CatalogModel[], query: string): CatalogModel[] {
  const needle = clean(query).toLowerCase();
  return needle === ""
    ? models
    : models.filter((m) => [m.id, m.label, m.vendor].some((text) => text.toLowerCase().includes(needle)));
}

// ---------- HTTP ----------

export const MODEL_SETTINGS_URL = "/api/settings/models";
export const MODEL_SETTINGS_KEY = ["model-settings"] as const;
export const modelCatalogKey = (provider: ProviderID | null) => ["model-catalog", provider] as const;

async function readError(res: Response): Promise<string> {
  const text = await res.text().catch(() => "");
  try {
    const body = JSON.parse(text) as { error?: unknown };
    if (typeof body.error === "string" && body.error !== "") return body.error;
  } catch {
    // Not JSON; fall through to the raw text.
  }
  return text.trim() || `request failed: ${res.status}`;
}

export async function fetchModelSettings(): Promise<ModelSettings> {
  const res = await fetch(MODEL_SETTINGS_URL);
  if (!res.ok) throw new Error(await readError(res));
  return normalizeModelSettings(await res.json());
}

export async function saveModelSettings(settings: ModelSettings): Promise<ModelSettings> {
  const res = await fetch(MODEL_SETTINGS_URL, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(toPayload(settings)),
  });
  if (!res.ok) throw new Error(await readError(res));
  return normalizeModelSettings(await res.json());
}

export async function fetchModelCatalog(provider: ProviderID, options: { refresh?: boolean } = {}): Promise<ModelCatalog> {
  const suffix = options.refresh ? "?refresh=1" : "";
  const res = await fetch(`${MODEL_SETTINGS_URL}/${provider}${suffix}`);
  if (!res.ok) throw new Error(await readError(res));
  return normalizeCatalog(await res.json());
}

// ---------- react-query hooks ----------

export function useModelSettings() {
  return useQuery({ queryKey: MODEL_SETTINGS_KEY, queryFn: fetchModelSettings, gcTime: Infinity });
}

/** Saves the full settings object; on success the cache holds the saved copy. */
export function useSaveModelSettings() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (settings: ModelSettings) => saveModelSettings(settings),
    onSuccess: (saved) => {
      client.setQueryData(MODEL_SETTINGS_KEY, saved);
    },
  });
}

/** Model catalog for a provider; disabled until a provider is given. */
export function useModelCatalog(provider: ProviderID | null) {
  return useQuery({
    queryKey: modelCatalogKey(provider),
    queryFn: () => fetchModelCatalog(provider as ProviderID),
    enabled: provider !== null,
    staleTime: 30 * 60_000,
    gcTime: Infinity,
  });
}

/** Re-fetches a provider's catalog with ?refresh=1 and replaces the cached copy. */
export function useRefreshModelCatalog() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (provider: ProviderID) => fetchModelCatalog(provider, { refresh: true }),
    onSuccess: (catalog, provider) => {
      client.setQueryData(modelCatalogKey(provider), catalog);
    },
  });
}
