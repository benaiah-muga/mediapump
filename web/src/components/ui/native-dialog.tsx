import * as React from "react";
import { X } from "lucide-react";
import { cn } from "@/lib/utils";

interface NativeDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description?: string;
  children: React.ReactNode;
  footer?: React.ReactNode;
  className?: string;
  closeOnBackdrop?: boolean;
}

/**
 * Modal dialog using the native <dialog> element. The browser supplies the
 * accessible dialog semantics, focus containment, Esc handling, top layer, and
 * focus return; React only mirrors the open prop and listens for close.
 */
export function NativeDialog({
  open,
  onOpenChange,
  title,
  description,
  children,
  footer,
  className,
  closeOnBackdrop = false,
}: NativeDialogProps) {
  const ref = React.useRef<HTMLDialogElement>(null);
  const titleId = React.useId();
  const descriptionId = React.useId();

  React.useEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    if (open) {
      if (!dialog.open) dialog.showModal();
    } else if (dialog.open) {
      dialog.close();
    }
  }, [open]);

  React.useEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    const handleClose = () => onOpenChange(false);
    dialog.addEventListener("close", handleClose);
    return () => dialog.removeEventListener("close", handleClose);
  }, [onOpenChange]);

  return (
    <dialog
      ref={ref}
      className={cn(
        "studio-dialog m-auto w-[calc(100%-1.5rem)] max-w-2xl overflow-hidden rounded-xl border border-border bg-popover p-0 text-popover-foreground shadow-float",
        className,
      )}
      aria-labelledby={titleId}
      aria-describedby={description ? descriptionId : undefined}
      {...({ closedby: closeOnBackdrop ? "any" : "closerequest" } as React.HTMLAttributes<HTMLDialogElement>)}
    >
      <div className="flex max-h-[min(88dvh,920px)] flex-col">
        <header className="flex items-start justify-between gap-4 border-b border-border/70 px-5 py-4 sm:px-6">
          <div className="min-w-0">
            <h2 id={titleId} className="text-lg font-semibold leading-tight tracking-tight">
              {title}
            </h2>
            {description && (
              <p id={descriptionId} className="mt-1 text-sm leading-relaxed text-muted-foreground">
                {description}
              </p>
            )}
          </div>
          <button
            type="button"
            onClick={() => ref.current?.close()}
            className="inline-flex size-8 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
          >
            <X className="size-4" aria-hidden="true" />
            <span className="sr-only">Close</span>
          </button>
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-5 py-4 sm:px-6">{children}</div>
        {footer && (
          <footer className="flex flex-wrap items-center justify-end gap-2 border-t border-border/70 bg-muted/20 px-5 py-3 sm:px-6">
            {footer}
          </footer>
        )}
      </div>
    </dialog>
  );
}
