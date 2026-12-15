import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

interface PageHeaderProps {
  eyebrow: string;
  title: string;
  description?: string;
  actions?: ReactNode;
  className?: string;
}

export function PageHeader({ eyebrow, title, description, actions, className }: PageHeaderProps) {
  return (
    <header className={cn("mb-6 flex flex-col gap-5 md:flex-row md:items-end md:justify-between", className)}>
      <div className="max-w-2xl">
        <p className="mono-label mb-2">{eyebrow}</p>
        <h1 className="font-display text-[1.75rem] font-semibold leading-[1.08] tracking-[-0.035em] sm:text-[2.05rem]">{title}</h1>
        {description && <p className="mt-2 max-w-xl text-sm leading-relaxed text-muted-foreground">{description}</p>}
      </div>
      {actions && <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div>}
    </header>
  );
}

export function SectionHeader({
  label,
  title,
  action,
  className,
}: {
  label?: string;
  title: string;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("flex items-end justify-between gap-3", className)}>
      <div>
        {label && <p className="mono-label mb-1">{label}</p>}
        <h2 className="font-display text-[1.05rem] font-semibold tracking-[-0.02em]">{title}</h2>
      </div>
      {action}
    </div>
  );
}
