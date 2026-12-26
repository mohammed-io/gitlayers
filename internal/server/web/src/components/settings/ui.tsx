import type { ReactNode } from "react";

export const control =
  "focus-ring h-11 w-full min-w-0 rounded-md border border-ink-500 bg-ink-950 px-2.5 text-base text-txt-hi placeholder:text-txt-lo sm:h-9 sm:text-sm";

export function Section({ title, note, children }: { title: string; note?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2">
      <h3 className="mt-2 text-sm font-semibold text-txt-hi">{title}</h3>
      {note ? <p className="text-xs leading-5 text-txt-lo">{note}</p> : null}
      <div className="divide-y divide-ink-700 rounded-lg border border-ink-700 bg-ink-900">{children}</div>
    </section>
  );
}

export function Row({ title, description, children }: { title: ReactNode; description?: ReactNode; children?: ReactNode }) {
  return (
    <div className="flex flex-col gap-2 px-4 py-3 md:flex-row md:items-center md:justify-between md:gap-6">
      <div className="min-w-0 md:flex-1">
        <div className="text-sm font-medium text-txt-hi">{title}</div>
        {description ? <div className="mt-0.5 break-words text-xs leading-5 text-txt-lo">{description}</div> : null}
      </div>
      {children ? <div className="flex min-w-0 shrink-0 flex-col gap-2 sm:flex-row">{children}</div> : null}
    </div>
  );
}

export function Skeleton({ className = "" }: { className?: string }) {
  return <span aria-hidden="true" className={`block animate-pulse rounded bg-ink-700 motion-reduce:animate-none ${className}`} />;
}
