import { useState } from "react";
import { renderSVG } from "uqr";
import { useTunnel, type TunnelProvider } from "../lib/tunnel";
import { appLocation } from "../lib/location";
import { useProjects } from "../lib/projects";
import { isRemote } from "../lib/remote.ts";
import { useRoute } from "../router";
import { setUi, useUi } from "../store";
import { IconPhone } from "../ui/icons";
import { control, IconBtn, quietControl, segment, segmentGroup } from "../ui/kit";

const close = () => setUi({ phoneOpen: false });
const primary = `${control} border-acc-green/60 text-acc-green enabled:hover:bg-acc-green/10`;
const CHOICE = "gitlayers.tunnelProvider";

/** Opens the dialog, for the project on screen if there is one. Absent on the phone itself. */
export function PhoneButton() {
  const { projectID } = useRoute();
  if (isRemote) return null;
  return (
    <IconBtn
      label={projectID ? "Review this project on your phone" : "Review on your phone"}
      side="top"
      onClick={() => setUi({ phoneOpen: true })}
    >
      <IconPhone />
    </IconBtn>
  );
}

/** The QR code, dark on white so every camera can read it. */
function Code({ link }: { link: string }) {
  const svg = renderSVG(link, { border: 2 });
  return (
    <img
      src={`data:image/svg+xml;utf8,${encodeURIComponent(svg)}`}
      alt="QR code that opens this review on your phone"
      className="aspect-square w-full max-w-[260px] rounded-lg bg-white [image-rendering:pixelated]"
    />
  );
}

function Install({ provider, installing, install }: { provider: TunnelProvider; installing: boolean; install: () => void }) {
  return (
    <>
      <p className="text-sm text-txt-mid">{provider.name} is not on this computer yet.</p>
      {provider.installCommand ? (
        <>
          <p className="text-xs text-txt-lo">Installing runs this command on your computer:</p>
          <code className="rounded-md border border-ink-600 bg-ink-900 px-3 py-2 font-mono text-xs text-txt-hi">
            {provider.installCommand}
          </code>
          <div className="flex">
            <button type="button" onClick={install} disabled={installing} className={primary}>
              {installing ? "Installing… this can take a minute" : "Install it"}
            </button>
          </div>
        </>
      ) : null}
      <a href={provider.downloadUrl} target="_blank" rel="noreferrer" className="focus-ring text-xs text-acc-blue hover:underline">
        {provider.installCommand ? "Install it yourself instead" : `Get ${provider.name}, sign in, then open this again`}
      </a>
    </>
  );
}

/** Mounted only while open. */
function PhonePanel() {
  const project = useRoute().projectID ?? "";
  const name = useProjects().projects.find((p) => p.id === project)?.repo;
  const { status, error, starting, installing, start, stop, install } = useTunnel(project);
  const [choice, setChoice] = useState(() => localStorage.getItem(CHOICE));
  const [copied, setCopied] = useState(false);

  const providers = status?.providers ?? [];
  // The one running, else the last picked, else one that is ready to use.
  const provider =
    providers.find((p) => p.id === status?.provider) ??
    providers.find((p) => p.id === choice) ??
    providers.find((p) => p.installed) ??
    providers[0];
  const pick = (id: string) => {
    localStorage.setItem(CHOICE, id);
    setChoice(id);
  };
  // The phone opens the page you are on.
  const link = status?.url ? status.url + appLocation() : "";
  const what = project ? `only ${name ?? "this project"}` : "every open project";

  return (
    <div className="fixed inset-0 z-[100] bg-black/60" onClick={close}>
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="phone-share-title"
        tabIndex={-1}
        ref={(el) => {
          if (el && !el.contains(document.activeElement)) el.focus();
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") close();
        }}
        onClick={(e) => e.stopPropagation()}
        className="mx-auto mt-[8vh] flex max-h-[84vh] w-[420px] max-w-[calc(100vw-24px)] animate-popIn flex-col gap-3 overflow-y-auto rounded-xl border border-ink-500 bg-ink-800 p-4 shadow-float outline-none"
      >
        <div className="flex items-center gap-2">
          <h2 id="phone-share-title" className="flex-1 text-lg font-semibold text-txt-hi">
            Review on your phone
          </h2>
          <button type="button" onClick={close} className={quietControl}>
            Close
          </button>
        </div>
        <p className="text-sm text-txt-mid">
          This link opens <strong className="font-semibold text-txt-hi">{what}</strong>.
        </p>

        {error ? (
          <p role="alert" className="whitespace-pre-wrap break-words rounded-md border border-crit/40 px-3 py-2 text-xs text-crit">
            {error}
          </p>
        ) : null}

        {!provider ? (
          <p className="text-sm text-txt-lo">Checking…</p>
        ) : link ? (
          <>
            <div className="flex justify-center">
              <Code link={link} />
            </div>
            <p className="text-sm text-txt-mid">
              Scan it with your phone&rsquo;s camera.{" "}
              {provider.private ? "The phone must be signed in to your tailnet." : "A new link can take a few seconds to load."}
            </p>
            <p className="text-xs text-major">
              Treat this code like a password. Anyone who {provider.private ? "is on your tailnet and " : ""}has it can read
              the code and add review comments.
            </p>
            <div className="flex items-center gap-2">
              <button
                type="button"
                className={quietControl}
                onClick={() => void navigator.clipboard.writeText(link).then(() => setCopied(true))}
              >
                {copied ? "Link copied" : "Copy link"}
              </button>
              <button type="button" onClick={stop} className={quietControl}>
                Stop all sharing
              </button>
            </div>
          </>
        ) : (
          <>
            <div role="group" aria-label="Connect with" className={`${segmentGroup} self-start`}>
              {providers.map((p) => (
                <button
                  key={p.id}
                  type="button"
                  aria-pressed={p.id === provider.id}
                  disabled={starting}
                  onClick={() => pick(p.id)}
                  className={segment(p.id === provider.id)}
                >
                  {p.name}
                </button>
              ))}
            </div>
            <p className="text-sm text-txt-mid">{provider.about}</p>
            <p className="text-xs text-txt-lo">
              On your phone you can read, comment, approve and submit. Settings, installs and code changes stay on this
              computer.
            </p>
            {!provider.installed ? (
              <Install provider={provider} installing={installing} install={() => install(provider.id)} />
            ) : (
              <div className="flex items-center gap-2">
                <button type="button" onClick={() => start(provider.id)} disabled={starting} className={primary}>
                  {starting ? "Starting the tunnel…" : "Show QR code"}
                </button>
                {starting ? (
                  <button type="button" onClick={stop} className={quietControl}>
                    Cancel
                  </button>
                ) : null}
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
}

export default function PhoneShare() {
  const { phoneOpen } = useUi();
  return phoneOpen ? <PhonePanel /> : null;
}
