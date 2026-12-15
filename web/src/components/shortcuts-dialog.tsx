import { Link } from "react-router-dom";
import { Command } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { NAV_ITEMS } from "@/components/navigation";
import { useSettings } from "@/hooks/use-api";
import { shortcutLabel } from "@/lib/utils";
import type { ReactNode } from "react";

function Key({ children }: { children: ReactNode }) {
  return (
    <kbd className="inline-flex min-h-6 min-w-6 items-center justify-center rounded border border-border/90 bg-muted/60 px-1.5 py-0.5 font-mono text-[10px] font-medium leading-none text-foreground shadow-sm">
      {children}
    </kbd>
  );
}

function Row({ label, keys }: { label: string; keys: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-4 py-2">
      <span className="text-sm text-muted-foreground">{label}</span>
      <span className="flex shrink-0 items-center gap-1">{keys}</span>
    </div>
  );
}

export function ShortcutsDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { data } = useSettings();
  const shortcuts = data?.settings.shortcuts ?? [];
  const chordItems = NAV_ITEMS.filter((item) => item.chord);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <div className="mb-2 inline-flex size-10 items-center justify-center rounded-lg border border-border/80 bg-muted/40 text-brand">
            <Command className="size-5" aria-hidden="true" />
          </div>
          <DialogTitle>Keyboard shortcuts</DialogTitle>
          <DialogDescription>
            Move around Mediapump without reaching for the mouse. Shortcuts work anywhere in the app unless you're typing in a field.
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-5 sm:grid-cols-2">
          <section>
            <h3 className="mono-label mb-1.5">Your shortcuts</h3>
            <div className="divide-y divide-border/60">
              {shortcuts.map((shortcut) => (
                <Row
                  key={shortcut.id}
                  label={shortcut.label}
                  keys={shortcut.keys.split("+").map((part, index) => (
                    <Key key={`${shortcut.id}-${index}`}>{shortcutLabel(part)}</Key>
                  ))}
                />
              ))}
            </div>
            <p className="mt-3 text-xs leading-relaxed text-muted-foreground">Edit these in Settings → Shortcuts.</p>
          </section>
          <section>
            <h3 className="mono-label mb-1.5">Jump to a page</h3>
            <div className="divide-y divide-border/60">
              {chordItems.map((item) => (
                <Row
                  key={item.to}
                  label={item.label}
                  keys={
                    <>
                      <Key>G</Key>
                      <Key>{(item.chord ?? "").toUpperCase()}</Key>
                    </>
                  }
                />
              ))}
            </div>
          </section>
        </div>
        <section className="rounded-md border border-border/70 bg-muted/25 px-4 py-3">
          <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-xs text-muted-foreground">
            <span className="flex items-center gap-2">
              <span className="flex items-center gap-1">
                <Key>?</Key>
              </span>{" "}
              Show this reference
            </span>
            <span className="flex items-center gap-2">
              <span className="flex items-center gap-1">
                <Key>Esc</Key>
              </span>{" "}
              Close a dialog
            </span>
            <span className="flex items-center gap-2">
              <Key>G</Key> then a letter to jump
            </span>
          </div>
        </section>
        <DialogFooter>
          <Button asChild variant="outline" onClick={() => onOpenChange(false)}>
            <Link to="/settings">Open shortcut settings</Link>
          </Button>
          <Button onClick={() => onOpenChange(false)}>Close</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
