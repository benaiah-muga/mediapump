import { Download } from "lucide-react";
import { Button } from "@/components/ui/button";
import { isStandalone } from "@/lib/install-mode";

export function InstallInvite({ onInstall }: { onInstall: () => void }) {
  if (isStandalone()) return null;

  return (
    <aside
      aria-label="Install Mediapump"
      className="mb-5 flex flex-col gap-3 rounded-lg border border-brand/25 bg-brand/[0.055] px-4 py-3 sm:flex-row sm:items-center sm:justify-between"
    >
      <div className="flex items-start gap-3">
        <span className="mt-0.5 inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-brand/25 bg-background/50 text-brand">
          <Download className="size-4" aria-hidden="true" />
        </span>
        <div>
          <p className="text-sm font-medium text-foreground">Install Mediapump</p>
          <p className="mt-0.5 max-w-2xl text-xs leading-relaxed text-muted-foreground">
            Open it in its own window and keep the app one click away. Your browser controls the installation prompt.
          </p>
        </div>
      </div>
      <div className="flex shrink-0 items-center sm:ml-4">
        <Button type="button" size="sm" onClick={onInstall}>
          <Download /> Install app
        </Button>
      </div>
    </aside>
  );
}
