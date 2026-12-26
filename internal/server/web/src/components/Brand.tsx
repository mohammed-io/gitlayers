export function BrandMark({ size = 28 }: { size?: number }) {
  return (
    <svg
      width={size}
      height={Math.round((size / 28) * 24)}
      viewBox="0 0 28 24"
      fill="none"
      aria-hidden="true"
      className="shrink-0"
    >
      <path
        d="M8 2H2v20h6M20 2h6v20h-6"
        stroke="#62dfaa"
        strokeWidth="3"
        strokeLinecap="square"
      />
      <path
        d="m8.5 12 4 4 8-9"
        stroke="#62dfaa"
        strokeWidth="3"
        strokeLinecap="round"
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
          letsreview
        </span>
      ) : null}
    </span>
  );
}
