export function BrandMark({ size = 28 }: { size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="4 4 24 27"
      fill="none"
      aria-hidden="true"
      className="shrink-0"
    >
      <path
        d="m16 6 10 6-10 6-10-6Zm-10 12 10 6 10-6M6 23l10 6 10-6"
        stroke="#8db8ff"
        strokeWidth="2.5"
        strokeLinejoin="round"
      />
    </svg>
  );
}

export default function Brand({
  showWordmark = true,
  className = "",
}: {
  showWordmark?: boolean;
  className?: string;
}) {
  return (
    <span className={`flex min-w-0 items-center gap-2.5 ${className}`}>
      <BrandMark />
      {showWordmark ? (
        <span className="lr-brand-wordmark truncate text-[20px] font-bold leading-none tracking-[-0.02em] text-txt-hi">
          gitlayers
        </span>
      ) : null}
    </span>
  );
}
