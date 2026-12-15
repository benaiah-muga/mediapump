import { cn } from "@/lib/utils";

interface FilterOption<T extends string> {
  value: T;
  label: string;
}

/**
 * A row of toggle buttons for filters that change the content of one view.
 * Unlike ARIA tabs, this pattern needs no paired tabpanel and keeps the
 * surrounding content in the regular reading order.
 */
export function FilterTabs<T extends string>({
  value,
  onChange,
  options,
  label,
  className,
}: {
  value: T;
  onChange: (value: T) => void;
  options: readonly FilterOption<T>[];
  label: string;
  className?: string;
}) {
  return (
    <div
      role="group"
      aria-label={label}
      className={cn(
        "inline-flex h-9 max-w-full items-center gap-1 overflow-x-auto rounded-lg border border-border/70 bg-muted/50 p-1 text-muted-foreground no-scrollbar",
        className,
      )}
    >
      {options.map((option) => {
        const active = option.value === value;
        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={active}
            onClick={() => onChange(option.value)}
            className={cn(
              "inline-flex h-full shrink-0 items-center justify-center whitespace-nowrap rounded-md px-3 text-xs font-medium transition-all outline-offset-2 focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand",
              active ? "bg-card text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground",
            )}
          >
            {option.label}
          </button>
        );
      })}
    </div>
  );
}
