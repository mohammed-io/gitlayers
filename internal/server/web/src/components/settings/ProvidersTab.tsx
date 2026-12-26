import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  PROVIDER_IDS,
  PROVIDER_LABELS,
  type ProviderID,
} from "../../lib/model-settings";
import { harnessesQuery, useInstallAdapter, type Harness } from "../../lib/settings-data";
import { ProviderIcon } from "./ProviderIcon";
import { Skeleton } from "./ui";

function StatusLine({ harness, pending }: { harness?: Harness; pending: boolean }) {
  if (!harness) return pending ? <Skeleton className="mt-1.5 h-3 w-28" /> : <span className="text-xs text-txt-lo">Status unknown</span>;
  const ready = harness.status === "ready";
  return (
    <span className="mt-0.5 flex items-start gap-1.5 text-xs leading-5 text-txt-lo">
      <span aria-hidden="true" className={`mt-[7px] size-1.5 shrink-0 rounded-full ${ready ? "bg-acc-green" : "bg-[#efbd6b]"}`} />
      {harness.statusDetail}
    </span>
  );
}

function Heading({ children }: { children: string }) {
  return <h4 className="border-b border-ink-700 px-4 pb-2 pt-5 text-sm font-semibold text-txt-hi">{children}</h4>;
}

export function ProvidersTab({ preferred }: { preferred?: string }) {
  // Probing the CLIs is slow, so names render at once and status fills in.
  const query = useQuery(harnessesQuery);
  const [selected, setSelected] = useState<ProviderID>(
    () => PROVIDER_IDS.find((id) => id === preferred) ?? "opencode",
  );
  const harness = query.data?.find((h) => h.id === selected);
  const install = useInstallAdapter();

  return (
    <section className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold text-txt-hi">Providers</h3>
        <button
          type="button"
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
          className="focus-ring min-h-9 rounded-md px-2 text-xs text-txt-lo hover:bg-ink-800 hover:text-txt-hi"
        >
          {query.isFetching
            ? "Checking…"
            : query.dataUpdatedAt
              ? `Checked ${new Date(query.dataUpdatedAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })} · Refresh`
              : "Refresh"}
        </button>
      </div>
      {query.isError ? (
        <p role="alert" className="text-sm text-crit">
          {query.error.message}
        </p>
      ) : null}

      <div className="flex flex-col overflow-hidden rounded-lg border border-ink-700 bg-ink-900 md:flex-row">
        <ul className="shrink-0 divide-y divide-ink-700 border-b border-ink-700 md:w-60 md:border-b-0 md:border-r">
          {PROVIDER_IDS.map((id) => {
            const item = query.data?.find((h) => h.id === id);
            return (
              <li key={id}>
                <button
                  type="button"
                  aria-current={selected === id}
                  onClick={() => {
                    setSelected(id);
                    install.reset();
                  }}
                  className={`focus-ring w-full px-4 py-3 text-left ${selected === id ? "bg-ink-700" : "hover:bg-ink-800"}`}
                >
                  <span className="flex items-center gap-2">
                    <ProviderIcon id={id} />
                    <span className="text-sm font-medium text-txt-hi">{PROVIDER_LABELS[id]}</span>
                    <span className="font-mono text-xs text-txt-lo">{item?.version}</span>
                  </span>
                  <StatusLine harness={item} pending={query.isPending} />
                </button>
              </li>
            );
          })}
        </ul>

        <div className="min-w-0 flex-1 pb-2">
          <div className="border-b border-ink-700 px-4 py-3">
            <div className="flex items-baseline justify-between gap-2">
              <h4 className="flex items-center gap-2 text-base font-semibold text-txt-hi">
                <ProviderIcon id={selected} size={20} />
                {PROVIDER_LABELS[selected]}
              </h4>
              <span className="font-mono text-xs text-txt-lo">{harness?.version}</span>
            </div>
            <p className="mt-0.5 text-xs leading-5 text-txt-lo">{harness?.description}</p>
            <StatusLine harness={harness} pending={query.isPending} />
          </div>

          {harness && harness.status !== "ready" ? (
            <>
              <Heading>Finish setup</Heading>
              {harness.installable ? (
                <div className="flex flex-col items-start gap-2 px-4 pt-3">
                  <button
                    type="button"
                    disabled={install.isPending}
                    onClick={() => install.mutate(selected)}
                    className="focus-ring min-h-11 rounded-md bg-[#62dfaa] px-4 text-sm font-semibold text-[#10281f] hover:bg-[#7ce8bc] disabled:opacity-60 sm:min-h-9"
                  >
                    {install.isPending ? "Installing…" : "Install adapter"}
                  </button>
                  <p className="text-xs leading-5 text-txt-lo">Runs npm install -g on this computer.</p>
                  {install.isError ? (
                    <p role="alert" className="whitespace-pre-wrap break-words text-xs text-crit">
                      {install.error.message}
                    </p>
                  ) : null}
                </div>
              ) : (
              <ol className="list-decimal py-3 pl-9 pr-4 font-mono text-xs leading-6 text-txt-hi">
                {harness.setupInstructions.map((step) => (
                  <li key={step} className="break-words">{step}</li>
                ))}
              </ol>
              )}
            </>
          ) : null}

          {harness ? (
            <>
              <Heading>Runtime</Heading>
              <dl className="flex flex-col gap-3 px-4 py-3">
                {[
                  ["CLI", harness.binary, harness.binaryPath],
                  ["ACP adapter", harness.adapter, harness.adapterPath],
                ].map(([label, command, path]) => (
                  <div key={label} className="min-w-0">
                    <dt className="text-xs text-txt-lo">
                      {label} · <span className="font-mono">{command}</span>
                    </dt>
                    <dd className="mt-0.5 break-all font-mono text-xs leading-5 text-txt-hi">{path ?? "Not found on PATH"}</dd>
                  </div>
                ))}
              </dl>
            </>
          ) : null}
        </div>
      </div>
    </section>
  );
}
