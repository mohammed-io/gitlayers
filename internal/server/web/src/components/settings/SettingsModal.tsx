import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import {
  SETTINGS_TABS,
  closeSettings,
  showSettingsTab,
  splitSettings,
  type SettingsTab,
} from "../../lib/settings-route";
import {
  sameSettings,
  useModelSettings,
  useSaveModelSettings,
  validateModelSettings,
  type ModelSettings,
} from "../../lib/model-settings";
import { SHORTCUTS, SHORTCUT_GROUPS, isMacPlatform, keyLabel } from "../../lib/shortcuts";
import { Kbd } from "../../ui/kit";
import { IconX } from "../../ui/icons";
import { useLiveSettings } from "../../lib/settings-data";
import { StorageTab } from "./StorageTab";
import { ModelsTab } from "./ModelsTab";
import { ProvidersTab } from "./ProvidersTab";
import { Row, Section, Skeleton } from "./ui";

const TITLES: Record<SettingsTab, string> = { models: "Models", providers: "Providers", storage: "Storage", shortcuts: "Shortcuts" };

// Kept outside the component so Back does not silently drop unsaved edits.
let pendingEdits: ModelSettings | null = null;

function ShortcutsTab() {
  const mac = isMacPlatform();
  return SHORTCUT_GROUPS.map((group) => (
    <Section key={group} title={group}>
      {SHORTCUTS.filter((s) => s.group === group).map((s) => (
        <Row key={s.id} title={s.label}>
          <span className="flex gap-1">
            {s.keys.map((key) => (
              <Kbd key={key}>{keyLabel(key, mac)}</Kbd>
            ))}
          </span>
        </Row>
      ))}
    </Section>
  ));
}

function Loading() {
  return (
    <div role="status" aria-label="Loading settings" className="flex flex-col gap-2">
      <Skeleton className="mt-2 h-4 w-24" />
      <div className="divide-y divide-ink-700 rounded-lg border border-ink-700 bg-ink-900">
        {[0, 1, 2].map((i) => (
          <div key={i} className="flex items-center justify-between gap-6 px-4 py-4">
            <Skeleton className="h-4 w-32" />
            <Skeleton className="h-9 w-48" />
          </div>
        ))}
      </div>
    </div>
  );
}

function Panel({ tab }: { tab: SettingsTab }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [edits, setEditState] = useState(pendingEdits);
  const setEdits = (next: ModelSettings | null) => {
    pendingEdits = next;
    setEditState(next);
  };
  useLiveSettings();
  const saved = useModelSettings();
  const save = useSaveModelSettings();
  const draft = edits ?? saved.data ?? null;
  const dirty = !!edits && !!saved.data && !sameSettings(edits, saved.data);
  const errors = draft ? validateModelSettings(draft) : [];

  useEffect(() => {
    if (!ref.current?.open) ref.current?.showModal();
  }, []);

  const close = () => {
    if (dirty && !window.confirm("Discard unsaved settings?")) return;
    setEdits(null);
    closeSettings();
  };

  const edit = (next: ModelSettings) => {
    save.reset();
    setEdits(next);
  };

  const loadError = saved.isError ? (
    <p role="alert" className="text-sm text-crit">
      Could not load model settings: {saved.error.message}{" "}
      <button type="button" className="focus-ring underline" onClick={() => void saved.refetch()}>
        Try again
      </button>
    </p>
  ) : null;

  return (
    <dialog
      ref={ref}
      aria-label="Settings"
      onCancel={(e) => {
        e.preventDefault();
        close();
      }}
      onClick={(e) => e.target === e.currentTarget && close()}
      className="m-auto h-[min(760px,100dvh)] max-h-none w-[min(1040px,100vw)] max-w-none overflow-hidden border-ink-600 bg-ink-950 p-0 text-txt-hi backdrop:bg-black/70 sm:h-[min(760px,100dvh-32px)] sm:w-[min(1040px,100vw-32px)] sm:rounded-xl sm:border"
    >
      <div className="flex h-full flex-col md:flex-row">
        <nav aria-label="Settings sections" className="flex shrink-0 gap-1 overflow-x-auto border-b border-ink-700 bg-ink-900 p-2 md:w-52 md:flex-col md:border-b-0 md:border-r">
          {SETTINGS_TABS.map((name) => (
            <button
              key={name}
              type="button"
              aria-current={tab === name ? "page" : undefined}
              onClick={() => showSettingsTab(name)}
              className={`focus-ring min-h-11 rounded-md px-3 text-left text-sm font-medium md:min-h-9 ${
                tab === name ? "bg-ink-700 text-txt-hi" : "text-txt-lo hover:bg-ink-800 hover:text-txt-hi"
              }`}
            >
              {TITLES[name]}
            </button>
          ))}
        </nav>

        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
          <header className="flex h-12 shrink-0 items-center justify-between border-b border-ink-700 pl-5 pr-2">
            <h2 className="text-sm font-medium">
              <span className="text-txt-lo">Settings / </span>
              {TITLES[tab]}
            </h2>
            <button type="button" aria-label="Close settings" onClick={close} className="focus-ring inline-flex size-11 items-center justify-center rounded-md text-txt-lo hover:bg-ink-800 hover:text-txt-hi sm:size-9">
              <IconX size={14} />
            </button>
          </header>

          <div className="min-h-0 flex-1 overflow-y-auto px-4 pb-6 pt-2 sm:px-6">
            <div className={`mx-auto flex flex-col gap-4 ${tab === "providers" ? "" : "max-w-[760px]"}`}>
              {tab === "models" ? (loadError ?? (draft ? <ModelsTab draft={draft} onChange={edit} /> : <Loading />)) : null}
              {tab === "providers" ? <ProvidersTab preferred={draft?.defaultProvider} /> : null}
              {tab === "storage" ? <StorageTab /> : null}
              {tab === "shortcuts" ? <ShortcutsTab /> : null}
            </div>
          </div>

          {dirty || save.isError || save.isSuccess ? (
            <footer className="flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-ink-700 bg-ink-900 px-4 py-2">
              <p role="status" className={`mr-auto text-xs ${save.isError || errors.length ? "text-crit" : "text-txt-lo"}`}>
                {errors[0] ?? (save.isError ? `Not saved: ${save.error.message}` : dirty ? "Unsaved changes" : "Saved. Applies to the next review run.")}
              </p>
              {dirty ? (
                <>
                  <button type="button" onClick={() => setEdits(null)} className="focus-ring min-h-9 rounded-md px-3 text-sm text-txt-mid hover:bg-ink-800 hover:text-txt-hi">
                    Discard
                  </button>
                  <button
                    type="button"
                    disabled={save.isPending || errors.length > 0}
                    onClick={() => draft && save.mutate(draft, { onSuccess: () => setEdits(null) })}
                    className="focus-ring min-h-9 rounded-md bg-[#62dfaa] px-4 text-sm font-semibold text-[#10281f] hover:bg-[#7ce8bc] disabled:opacity-50"
                  >
                    {save.isPending ? "Saving…" : "Save changes"}
                  </button>
                </>
              ) : null}
            </footer>
          ) : null}
        </div>
      </div>
    </dialog>
  );
}

const subscribeHash = (onChange: () => void) => {
  window.addEventListener("hashchange", onChange);
  return () => window.removeEventListener("hashchange", onChange);
};

export default function SettingsModal() {
  const tab = useSyncExternalStore(subscribeHash, () => splitSettings(window.location.hash).tab);
  return tab ? <Panel tab={tab} /> : null;
}
