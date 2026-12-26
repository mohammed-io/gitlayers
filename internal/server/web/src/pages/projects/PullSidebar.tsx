import { useState, type ReactNode } from "react";
import { usePullOptions, type PullAction, type PullDetail } from "../../lib/pull-detail";
import { Avatar, ConfirmButton } from "./PullControls";
import PullPicker from "./PullPicker";
import { IconComment, IconPencil } from "../../ui/icons";

type Run = (action: PullAction) => void;

const small = "focus-ring min-h-9 rounded-md px-3 text-xs font-semibold disabled:opacity-50";
const link = "focus-ring rounded text-left text-acc-blue hover:underline disabled:opacity-50";

function Section({
  title,
  onEdit,
  editing,
  picker,
  children,
}: {
  title: string;
  onEdit?: () => void;
  editing?: boolean;
  picker?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="border-b border-ink-700 py-2 text-xs">
      <div className="relative">
        {onEdit ? (
          <button type="button" aria-haspopup="dialog" aria-expanded={editing} aria-label={`Edit ${title.toLowerCase()}`} onClick={onEdit} className="focus-ring group -mx-2 flex min-h-9 w-[calc(100%+1rem)] items-center justify-between gap-2 rounded-md px-2 text-left hover:bg-ink-800">
            <h3 className="font-semibold text-txt-mid group-hover:text-txt-hi">{title}</h3>
            <span aria-hidden="true" className="text-txt-lo group-hover:text-txt-hi"><IconPencil size={13} /></span>
          </button>
        ) : (
          <h3 className="flex min-h-9 items-center font-semibold text-txt-mid">{title}</h3>
        )}
        {editing ? picker : null}
      </div>
      <div className="flex flex-col gap-1.5 pb-1 text-txt-lo">{children}</div>
    </section>
  );
}

const REVIEW: Record<string, string> = {
  requested: "Waiting",
  approved: "Approved",
  changes_requested: "Changes requested",
  commented: "Commented",
};

export default function PullSidebar({
  url,
  pull,
  run,
  pending,
  onShowComments,
}: {
  url: string;
  pull: PullDetail;
  run: Run;
  pending: boolean;
  onShowComments: () => void;
}) {
  const [editing, setEditing] = useState<"reviewers" | "assignees" | "labels" | "milestone" | null>(null);
  const options = usePullOptions(url, editing !== null);
  const toggle = (name: NonNullable<typeof editing>) => () => setEditing((now) => (now === name ? null : name));
  const editable = (name: NonNullable<typeof editing>) => (pull.canWrite ? toggle(name) : undefined);
  const apply = (action: PullAction) => {
    setEditing(null);
    run(action);
  };
  const people = (options.data?.users ?? []).map((u) => ({ id: u.login, label: u.login, icon: <Avatar user={u} size={16} /> }));
  const open = pull.state === "open";
  const close = () => setEditing(null);
  const assigned = pull.assignees.map((u) => u.login);

  return (
    <aside aria-label="Pull request details" className="min-w-0">
      <button type="button" onClick={onShowComments} className="focus-ring -mx-2 flex min-h-9 w-[calc(100%+1rem)] items-center gap-2 rounded-md border-b border-ink-700 px-2 text-left text-xs font-semibold text-acc-blue hover:bg-ink-800">
        <IconComment size={14} /> Go to comments
      </button>
      <Section title="Activity">
        <span className="flex justify-between">Force pushes <span className="tabular-nums text-txt-hi">{pull.forcePushes}</span></span>
        <a className={link} href={url} target="_blank" rel="noreferrer noopener">View all activity</a>
      </Section>

      <Section title="Reviewers" editing={editing === "reviewers"} onEdit={editable("reviewers")} picker={
          <PullPicker
            label="Reviewers"
            onClose={close}
            items={people.filter((p) => p.id !== pull.author.login)}
            initial={pull.reviewers.filter((r) => r.state === "requested").map((r) => r.login)}
            loading={options.isPending}
            pending={pending}
            actions={[
              { label: "Request review", run: (logins) => apply({ action: "set-reviewers", logins }) },
              { label: "Request review & assign", needsChoice: true, run: (logins) => apply({ action: "request-review-and-assign", logins }) },
            ]}
          />
        }>
        {pull.reviewers.map((r) => (
          <span key={r.login} className="flex items-center gap-2">
            <Avatar user={r} />
            <span className="min-w-0 flex-1 truncate text-txt-hi">{r.login}</span>
            <span>{REVIEW[r.state]}</span>
          </span>
        ))}
        {!pull.reviewers.length ? <span>No reviewers</span> : null}
      </Section>

      <Section title="Assignees" editing={editing === "assignees"} onEdit={editable("assignees")} picker={
          <PullPicker
            label="Assignees"
            onClose={close} items={people} initial={assigned} loading={options.isPending} pending={pending} actions={[{ label: "Save assignees", run: (logins) => apply({ action: "set-assignees", logins }) }]} />
        }>
        {pull.assignees.map((u) => (
          <span key={u.login} className="flex items-center gap-2">
            <Avatar user={u} />
            <span className="truncate text-txt-hi">{u.login}</span>
          </span>
        ))}
        {!assigned.length ? <span>No one assigned</span> : null}
        {pull.canWrite && pull.viewerLogin && !assigned.includes(pull.viewerLogin) ? (
          <button type="button" disabled={pending} className={link} onClick={() => run({ action: "set-assignees", logins: [...assigned, pull.viewerLogin] })}>
            Assign yourself
          </button>
        ) : null}
      </Section>

      <Section title="Labels" editing={editing === "labels"} onEdit={editable("labels")} picker={
          <PullPicker
            label="Labels"
            onClose={close}
            items={(options.data?.labels ?? []).map((l) => ({ id: l.name, label: l.name, icon: <span className="size-2 shrink-0 rounded-full" style={{ background: `#${l.color}` }} /> }))}
            initial={pull.labels.map((l) => l.name)}
            loading={options.isPending}
            pending={pending}
            actions={[{ label: "Save labels", run: (labels) => apply({ action: "set-labels", labels }) }]}
          />
        }>
        {pull.labels.length ? (
          <span className="flex flex-wrap gap-1">
            {pull.labels.map((l) => (
              <span key={l.name} className="inline-flex items-center gap-1.5 rounded-full border border-ink-600 px-2 py-0.5 text-txt-hi">
                <span className="size-2 rounded-full" style={{ background: `#${l.color}` }} />
                {l.name}
              </span>
            ))}
          </span>
        ) : <span>None yet</span>}
      </Section>

      <Section title="Milestone" editing={editing === "milestone"} onEdit={editable("milestone")} picker={
          <PullPicker
            label="Milestone"
            onClose={close}
            single
            items={(options.data?.milestones ?? []).map((m) => ({ id: String(m.number), label: m.title }))}
            initial={pull.milestone ? [String(pull.milestone.number)] : []}
            loading={options.isPending}
            pending={pending}
            actions={[{ label: "Save milestone", run: ([id]) => apply({ action: "set-milestone", number: Number(id ?? 0) }) }]}
          />
        }>
        <span className={pull.milestone ? "text-txt-hi" : ""}>{pull.milestone?.title ?? "No milestone"}</span>
      </Section>

      <Section title="Projects">
        {pull.projects.map((p) => <a key={p.url} className={link} href={p.url} target="_blank" rel="noreferrer noopener">{p.title}</a>)}
        {!pull.projects.length ? <span>None yet</span> : null}
      </Section>
      <Section title="Development">
        {pull.linkedIssues.map((i) => <a key={i.url} className={link} href={i.url} target="_blank" rel="noreferrer noopener">#{i.number} {i.title}</a>)}
        {!pull.linkedIssues.length ? <span>No linked issues</span> : null}
      </Section>
      <Section title="Deployments">
        {pull.deployments.map((d) => <a key={d.environment} className={link} href={d.url || url} target="_blank" rel="noreferrer noopener">{d.environment} · {d.state}</a>)}
        {!pull.deployments.length ? <span>No deployments yet</span> : null}
      </Section>
      <Section title={`${pull.participants.length} participant${pull.participants.length === 1 ? "" : "s"}`}>
        <span className="flex flex-wrap gap-1.5">
          {pull.participants.map((u) => <span key={u.login} title={u.login}><Avatar user={u} size={28} /></span>)}
        </span>
      </Section>

      {pull.canWrite && pull.state !== "merged" ? (
        <div className="flex flex-col items-start gap-1 py-3 text-xs">
          {open ? (
            <button type="button" disabled={pending} className={`${small} text-txt-mid hover:bg-ink-800`} onClick={() => run({ action: pull.isDraft ? "ready-for-review" : "convert-to-draft" })}>
              {pull.isDraft ? "Ready for review" : "Convert to draft"}
            </button>
          ) : null}          <ConfirmButton label={pull.locked ? "Unlock conversation" : "Lock conversation"} confirm={pull.locked ? "Yes, unlock" : "Yes, lock it"} disabled={pending} onConfirm={() => run({ action: pull.locked ? "unlock" : "lock" })} className={`${small} text-txt-mid hover:bg-ink-800`} />
        </div>
      ) : null}
    </aside>
  );
}
