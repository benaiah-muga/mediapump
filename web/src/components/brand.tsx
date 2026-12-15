import { cn } from "@/lib/utils";

export function BrandMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 64 64" className={cn("size-8 shrink-0", className)} aria-hidden="true">
      <rect x="1" y="1" width="62" height="62" rx="15" fill="#0B0E11" />
      <rect x="3.5" y="3.5" width="57" height="57" rx="12.5" fill="#10141A" stroke="#202730" strokeWidth="0.8" />
      <g fill="none" stroke="#D6A756" strokeLinecap="round">
        <path d="M32 11v4.3" strokeWidth="2" />
        <path d="M22.5 13.1l2 3.7" strokeWidth="1.6" opacity=".9" />
        <path d="M41.5 13.1l-2 3.7" strokeWidth="1.6" opacity=".9" />
        <path d="M14.7 20l3.4 2.5" strokeWidth="1.4" opacity=".65" />
        <path d="M49.3 20l-3.4 2.5" strokeWidth="1.4" opacity=".65" />
        <path d="M10 29l4.2.5" strokeWidth="1.2" opacity=".4" />
        <path d="M54 29l-4.2.5" strokeWidth="1.2" opacity=".4" />
      </g>
      <path d="M32 21.5v19.3" fill="none" stroke="#F2EEE5" strokeWidth="4.4" strokeLinecap="round" />
      <path d="M22.8 32.8 32 42l9.2-9.2" fill="none" stroke="#F2EEE5" strokeWidth="4.4" strokeLinecap="round" strokeLinejoin="round" />
      <circle cx="32" cy="49.6" r="1.15" fill="#D6A756" />
    </svg>
  );
}

export function BrandWordmark({ className }: { className?: string }) {
  return <span className={cn("font-display text-[1.2rem] font-semibold leading-none tracking-[-0.03em]", className)}>Mediapump</span>;
}

export function BrandLockup({ className, compact = false }: { className?: string; compact?: boolean }) {
  return (
    <span className={cn("inline-flex items-center gap-2.5", className)}>
      <BrandMark className="size-[30px]" />
      {!compact && (
        <span className="flex flex-col gap-0.5">
          <BrandWordmark />
          <span className="font-mono text-[8px] uppercase tracking-[0.22em] text-muted-foreground">Local media engine</span>
        </span>
      )}
    </span>
  );
}
