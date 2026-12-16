import { cn } from "@/lib/utils";

interface NativeProgressProps {
  value?: number;
  label: string;
  className?: string;
}

/**
 * Progress uses the native progress element so assistive technology receives
 * the completion state without a custom ARIA implementation.
 */
export function NativeProgress({ value, label, className }: NativeProgressProps) {
  return (
    <progress
      className={cn("studio-progress block h-1.5 w-full", className)}
      max={100}
      value={value === undefined ? undefined : Math.max(0, Math.min(100, value))}
      aria-label={label}
    />
  );
}
