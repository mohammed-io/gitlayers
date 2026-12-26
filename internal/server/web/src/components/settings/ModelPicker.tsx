import { useState, useSyncExternalStore } from "react";
import {
  PROVIDER_LABELS,
  filterCatalog,
  isProviderID,
  useModelCatalog,
  useRefreshModelCatalog,
  type CatalogModel,
  type ProviderID,
} from "../../lib/model-settings";
import { useReadyProviders } from "../../lib/settings-data";
import { ProviderIcon } from "./ProviderIcon";
import { control } from "./ui";

export type ModelChoice = { provider: string; model: string; effort: string };

function ModelName({ label, vendor }: { label: string; vendor?: string }) {
  return (
    <>
      <span className="truncate">{label}</span>
      {vendor ? <span className="max-w-[45%] shrink-0 truncate text-xs text-txt-lo">{vendor}</span> : null}
    </>
  );
}

// ---------- favorites (per browser) ----------

const KEY = "lr-model-favorites";
const listeners = new Set<() => void>();
const readRaw = () => {
  try {
    return localStorage.getItem(KEY) ?? "[]";
  } catch {
    return "[]";
  }
};
const parse = (raw: string): string[] => {
  try {
    const value: unknown = JSON.parse(raw);
    return Array.isArray(value) ? value.filter((v): v is string => typeof v === "string") : [];
  } catch {
    return [];
  }
};
const subscribe = (onChange: () => void) => {
  listeners.add(onChange);
  return () => void listeners.delete(onChange);
};
const toggleFavorite = (key: string) => {
  const list = parse(readRaw());
  localStorage.setItem(KEY, JSON.stringify(list.includes(key) ? list.filter((k) => k !== key) : [...list, key]));
  listeners.forEach((notify) => notify());
};

// ---------- icons ----------

function Star({ filled }: { filled: boolean }) {
  return (
    <svg width="15" height="15" viewBox="0 0 16 16" fill={filled ? "#efbd6b" : "none"} stroke={filled ? "#efbd6b" : "currentColor"} strokeWidth="1.3" strokeLinejoin="round" aria-hidden="true">
      <path d="M8 1.8l1.9 3.9 4.3.6-3.1 3 .7 4.3L8 11.6l-3.8 2 .7-4.3-3.1-3 4.3-.6z" />
    </svg>
  );
}

function Check() {
  return (
    <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true">
      <path d="M3 8.5l3.2 3L13 4.5" />
    </svg>
  );
}

const option = "focus-ring flex min-h-11 w-full min-w-0 items-center gap-2 rounded-md px-2.5 text-left text-sm hover:bg-ink-700 sm:min-h-9";

// ---------- picker ----------

type Props = {
  label: string;
  value: ModelChoice;
  inherited: ModelChoice;
  /** When set, the picker is limited to this provider and hides the rail. */
  only?: ProviderID;
  onChange: (next: ModelChoice) => void;
};

function PickerWindow({ label, value, inherited, only, onChange, onClose }: Props & { onClose: () => void }) {
  const favorites = parse(useSyncExternalStore(subscribe, readRaw));
  const current = only ?? (value.provider || inherited.provider);
  const [tab, setTab] = useState<ProviderID | "favorites">(isProviderID(current) ? current : "favorites");
  const [query, setQuery] = useState("");

  const selectedProvider = only ?? (value.provider || inherited.provider);
  const selectedModel = value.model || inherited.model;
  const ready = useReadyProviders();
  // Every provider's list is needed only for the favorites tab.
  const catalogs = {
    agy: useModelCatalog(tab === "agy" || tab === "favorites" || selectedProvider === "agy" ? "agy" : null),
    opencode: useModelCatalog(tab === "opencode" || tab === "favorites" || selectedProvider === "opencode" ? "opencode" : null),
    codex: useModelCatalog(tab === "codex" || tab === "favorites" || selectedProvider === "codex" ? "codex" : null),
    claude: useModelCatalog(tab === "claude" || tab === "favorites" || selectedProvider === "claude" ? "claude" : null),
  };
  const refresh = useRefreshModelCatalog();
  const active = tab === "favorites" ? null : catalogs[tab];

  const rows: Array<CatalogModel & { provider: ProviderID }> =
    tab === "favorites"
      ? ready.flatMap((p) =>
          filterCatalog(catalogs[p].data?.models ?? [], query)
            .filter((m) => favorites.includes(`${p}/${m.id}`))
            .map((m) => ({ ...m, provider: p })),
        )
      : filterCatalog(active?.data?.models ?? [], query).map((m) => ({ ...m, provider: tab }));

  const chosenCatalog = isProviderID(selectedProvider) ? catalogs[selectedProvider].data : undefined;
  const chosen = chosenCatalog?.models.find((m) => m.id === selectedModel);
  const effortName = chosenCatalog?.effortLabel ?? "Effort";

  const pickModel = (provider: ProviderID, model: string) => onChange({ provider, model, effort: "" });
  const pickEffort = (effort: string) => {
    onChange({ ...value, effort });
    onClose();
  };

  return (
    <dialog
      ref={(node) => {
        if (node && !node.open) {
          node.showModal();
          node.querySelector("input")?.focus();
        }
      }}
      aria-label={`${label} model`}
      onCancel={(e) => {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }}
      onClick={(e) => {
        e.stopPropagation();
        if (e.target === e.currentTarget) onClose();
      }}
      className="m-auto h-[min(520px,100dvh-24px)] w-[min(720px,100vw-16px)] max-w-none overflow-hidden rounded-xl border border-ink-500 bg-ink-800 p-0 text-txt-hi shadow-float backdrop:bg-black/60"
    >
      <div className="flex h-full min-h-0 flex-col sm:flex-row">
        {only ? null : (
          <nav aria-label="Providers" className="flex shrink-0 gap-1 border-b border-ink-700 p-1.5 sm:flex-col sm:border-b-0 sm:border-r">
            <button type="button" aria-label="Favorites" title="Favorites" aria-pressed={tab === "favorites"} onClick={() => setTab("favorites")} className={`focus-ring flex size-11 items-center justify-center rounded-md hover:bg-ink-700 ${tab === "favorites" ? "bg-ink-700" : ""}`}>
              <Star filled={tab === "favorites"} />
            </button>
            {ready.map((p) => (
              <button
                key={p}
                type="button"
                aria-label={PROVIDER_LABELS[p]}
                title={PROVIDER_LABELS[p]}
                aria-pressed={tab === p}
                onClick={() => setTab(p)}
                className={`focus-ring relative flex size-11 items-center justify-center rounded-md text-xs font-semibold hover:bg-ink-700 ${tab === p ? "bg-ink-700 text-txt-hi" : "text-txt-lo"}`}
              >
                <ProviderIcon id={p} size={20} />
                {selectedProvider === p ? <span className="absolute right-0.5 top-2 h-7 w-0.5 rounded-full bg-acc-blue" /> : null}
              </button>
            ))}
          </nav>
        )}

        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
          <form
            className="border-b border-ink-700 px-3 py-2"
            onSubmit={(e) => {
              e.preventDefault();
              if (rows[0]) pickModel(rows[0].provider, rows[0].id);
            }}
          >
            <input autoFocus className={control} aria-label="Search models" placeholder="Search models…" value={query} autoComplete="off" spellCheck={false} onChange={(e) => setQuery(e.target.value)} />
          </form>
          <ul className="min-h-0 flex-1 overflow-y-auto p-1.5">
            <li>
              <button type="button" className={`${option} text-txt-mid`} onClick={() => onChange({ provider: "", model: "", effort: "" })}>
                <span className="min-w-0 flex-1 truncate">{inherited.model && tab === inherited.provider ? `Inherit: ${rows.find((m) => m.id === inherited.model)?.label ?? inherited.model}` : "Use the default"}</span>
                {!value.model ? <Check /> : null}
              </button>
            </li>
            {rows.map((m) => {
              const key = `${m.provider}/${m.id}`;
              const on = m.id === selectedModel && m.provider === selectedProvider;
              const starred = favorites.includes(key);
              return (
                <li key={key} className={`flex items-center rounded-md pr-1 hover:bg-ink-700 [contain-intrinsic-size:auto_36px] [content-visibility:auto] ${on ? "bg-ink-700" : ""}`}>
                  <button type="button" aria-pressed={on} title={m.id} className="focus-ring flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-md px-2.5 text-left text-sm sm:min-h-9" onClick={() => pickModel(m.provider, m.id)}>
                    <ProviderIcon id={m.provider} />
                    <span className="flex min-w-0 flex-1 items-baseline gap-2">
                      <ModelName label={m.label} vendor={m.vendor} />
                    </span>
                    {on ? <Check /> : null}
                  </button>
                  <button type="button" aria-label={`Favorite ${m.label}`} aria-pressed={starred} onClick={() => toggleFavorite(key)} className="focus-ring flex size-11 shrink-0 items-center justify-center rounded text-txt-lo hover:text-txt-hi sm:size-8">
                    <Star filled={starred} />
                  </button>
                </li>
              );
            })}
            {active?.isPending ? (
              <li role="status" className="px-2.5 py-3 text-sm text-txt-lo">Asking {PROVIDER_LABELS[tab as ProviderID]} for its models…</li>
            ) : null}
            {active?.isError ? <li role="alert" className="px-2.5 py-3 text-sm text-crit">{active.error.message}</li> : null}
            {active?.data && !active.data.models.length ? (
              <li className="px-2.5 py-3 text-xs leading-5 text-txt-lo">
                {active.data.note || "This provider lists no models"}.
              </li>
            ) : null}
            {tab === "favorites" && !rows.length ? <li className="px-2.5 py-3 text-xs text-txt-lo">Star a model to keep it here.</li> : null}
          </ul>
          <div className="flex items-center justify-between gap-2 border-t border-ink-700 px-3 py-2">
            {tab === "favorites" ? <span /> : (
              <button type="button" disabled={refresh.isPending} onClick={() => refresh.mutate(tab)} className="focus-ring min-h-9 rounded-md px-2 text-xs text-txt-lo hover:bg-ink-700 hover:text-txt-hi disabled:opacity-60">
                {refresh.isPending ? "Refreshing…" : "Refresh list"}
              </button>
            )}
            <button type="button" onClick={onClose} className="focus-ring min-h-9 rounded-md border border-ink-500 px-4 text-sm font-medium hover:bg-ink-700">Done</button>
          </div>
        </div>

        <div className="flex max-h-[40%] shrink-0 flex-col border-t border-ink-700 sm:max-h-none sm:w-52 sm:border-l sm:border-t-0">
          <div className="border-b border-ink-700 px-3 py-2">
            <div className="text-sm font-medium">{effortName}</div>
            <div className="truncate text-xs text-txt-lo">{chosen?.label ?? (selectedModel || "No model chosen")}</div>
          </div>
          <div className="min-h-0 overflow-y-auto p-1.5">
            {chosen?.efforts.length ? (
              <>
                <button type="button" className={`${option} text-txt-mid`} onClick={() => pickEffort("")}>
                  <span className="flex-1">{inherited.effort ? `Inherit: ${inherited.effort}` : "Default"}</span>
                  {!value.effort ? <Check /> : null}
                </button>
                {chosen.efforts.map((e) => (
                  <button key={e.id} type="button" aria-pressed={value.effort === e.id} className={option} onClick={() => pickEffort(e.id)}>
                    <span className="flex-1 truncate">{e.label}</span>
                    {e.id === chosen.defaultEffort ? <span className="text-xs text-txt-lo">Default</span> : null}
                    {value.effort === e.id ? <Check /> : null}
                  </button>
                ))}
              </>
            ) : (
              <p className="p-2 text-xs leading-5 text-txt-lo">
                {selectedModel ? `No ${effortName.toLowerCase()} levels for this model.` : "Choose a model to see its levels."}
              </p>
            )}
          </div>
        </div>
      </div>
    </dialog>
  );
}

export function ModelPicker(props: Props) {
  const [open, setOpen] = useState(false);
  const { label, value, inherited, only } = props;
  const provider = only ?? (value.provider || inherited.provider);
  const model = value.model || inherited.model;
  const effort = value.effort || inherited.effort;
  // Show the same names the list shows; an unlisted model keeps its typed id.
  const listed = useModelCatalog(isProviderID(provider) ? provider : null).data?.models.find((m) => m.id === model);
  const name = listed?.label ?? model;
  const level = listed?.efforts.find((e) => e.id === effort)?.label ?? effort;
  const overridden = !!(value.model || value.effort || value.provider);
  return (
    <>
      <button type="button" aria-label={`${label} model`} aria-haspopup="dialog" onClick={() => setOpen(true)} className={`${control} flex items-center gap-2 text-left hover:border-ink-400 sm:w-80`}>
        {!only && isProviderID(provider) ? <ProviderIcon id={provider} /> : null}
        <span className={`flex min-w-0 flex-1 items-baseline gap-2 ${overridden ? "text-txt-hi" : "text-txt-lo"}`}>
          <ModelName label={name || "Provider's default"} vendor={listed?.vendor} />
          {level ? <span className="shrink-0 text-txt-lo">· {level}</span> : null}
        </span>
        {overridden ? null : <span className="text-xs text-txt-lo">inherited</span>}
      </button>
      {open ? <PickerWindow {...props} onClose={() => setOpen(false)} /> : null}
    </>
  );
}
