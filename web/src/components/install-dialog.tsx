import { useMemo, useState } from "react";
import { Check, Copy, Download, Laptop, MoreHorizontal, Share } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

function isStandalone() {
  if (typeof window === "undefined") return false;
  const nav = navigator as Navigator & { standalone?: boolean };
  return window.matchMedia("(display-mode: standalone)").matches || nav.standalone === true;
}

function browserFamily(): "chromium" | "safari" | "other" {
  const ua = navigator.userAgent;
  if (/firefox|fxios/i.test(ua)) return "other";
  if (/safari/i.test(ua) && !/chrome|chromium|edg|opr|crios/i.test(ua)) return "safari";
  if (/chrome|chromium|edg|opr/i.test(ua)) return "chromium";
  return "other";
}

function Step({ n, children }: { n: number; children: React.ReactNode }) {
  return (
    <li className="flex gap-3 text-sm leading-relaxed text-muted-foreground">
      <span className="mt-0.5 inline-flex size-5 shrink-0 items-center justify-center rounded-full border border-border bg-muted/60 font-mono text-[10px] text-foreground">
        {n}
      </span>
      <span>{children}</span>
    </li>
  );
}

export function InstallDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const standalone = isStandalone();
  const defaultTab = useMemo(browserFamily, []);
  const [copied, setCopied] = useState(false);
  const ua = navigator.userAgent;
  const isWindows = /Windows/i.test(ua);
  const command = isWindows ? "mediapumpd.exe install-service" : "mediapumpd install-service";

  const copyCommand = async () => {
    try {
      await navigator.clipboard.writeText(command);
      setCopied(true);
      toast.success("Service command copied");
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      toast.error("Clipboard access was blocked", { description: "Select the command and copy it manually." });
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <div className="mb-2 inline-flex size-10 items-center justify-center rounded-lg border border-border/80 bg-muted/40 text-brand">
            <Download className="size-5" aria-hidden="true" />
          </div>
          <DialogTitle>Install Mediapump</DialogTitle>
          <DialogDescription>
            Install the app from your browser to open it in its own window and add it to your applications. The Go daemon keeps running in
            the background — the installed app is the control surface, not the download engine.
          </DialogDescription>
        </DialogHeader>

        {standalone && (
          <div className="flex items-start gap-3 rounded-lg border border-success/25 bg-success/[0.06] p-4">
            <span className="mt-0.5 inline-flex size-6 items-center justify-center rounded-full bg-success/15 text-success">
              <Check className="size-3.5" />
            </span>
            <div>
              <p className="text-sm font-medium text-foreground">You're using the installed app</p>
              <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                Mediapump is running in standalone mode. You can pin it to your dock or taskbar from your operating system.
              </p>
            </div>
          </div>
        )}

        <div className="rounded-lg border border-border/70 bg-muted/25">
          <Tabs defaultValue={defaultTab}>
            <div className="flex flex-col gap-3 border-b border-border/70 p-3 sm:flex-row sm:items-center sm:justify-between sm:p-4">
              <div>
                <p className="text-sm font-medium">Install from your browser's own controls</p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  Mediapump never pops up its own install prompt. Your browser decides.
                </p>
              </div>
              <TabsList className="h-auto w-fit">
                <TabsTrigger value="chromium">Chrome / Edge</TabsTrigger>
                <TabsTrigger value="safari">Safari</TabsTrigger>
                <TabsTrigger value="other">Other</TabsTrigger>
              </TabsList>
            </div>
            <TabsContent value="chromium" className="mt-0 p-4 sm:p-5">
              <ol className="space-y-3">
                <Step n={1}>
                  Open this page in Chrome or Edge at{" "}
                  <code className="font-mono text-[11px] text-foreground">{window.location.origin}</code>.
                </Step>
                <Step n={2}>
                  Click the install icon in the address bar — it looks like a small monitor with a down arrow. If you don't see it, open the
                  browser menu.
                </Step>
                <Step n={3}>
                  Choose{" "}
                  <span className="inline-flex items-center gap-1 text-foreground">
                    <Laptop className="size-3.5" /> Install Mediapump
                  </span>
                  , <span className="text-foreground">Install app</span>, or{" "}
                  <span className="inline-flex items-center gap-1 text-foreground">
                    Apps <MoreHorizontal className="size-3.5" /> Install this site as an app
                  </span>{" "}
                  depending on your browser version.
                </Step>
                <Step n={4}>Confirm. Mediapump opens in its own standalone window and appears with your other applications.</Step>
              </ol>
            </TabsContent>
            <TabsContent value="safari" className="mt-0 p-4 sm:p-5">
              <ol className="space-y-3">
                <Step n={1}>Open Mediapump in Safari on this device.</Step>
                <Step n={2}>
                  On a Mac choose <span className="text-foreground">File → Add to Dock</span>; on iPhone or iPad tap{" "}
                  <span className="inline-flex items-center gap-1 text-foreground">
                    <Share className="size-3.5" /> Share
                  </span>{" "}
                  and choose <span className="text-foreground">Add to Home Screen</span>.
                </Step>
                <Step n={3}>Confirm the name and icon. Safari adds Mediapump as a standalone web app.</Step>
              </ol>
            </TabsContent>
            <TabsContent value="other" className="mt-0 p-4 sm:p-5">
              <ol className="space-y-3">
                <Step n={1}>
                  On Firefox for Android, open the browser menu and choose <span className="text-foreground">Install</span> or{" "}
                  <span className="text-foreground">Add to Home screen</span>.
                </Step>
                <Step n={2}>
                  Desktop install support varies by Firefox version and operating system. If your browser doesn't offer an install action,
                  use Chrome, Edge, or Safari for the installed-app experience.
                </Step>
                <Step n={3}>The daemon and all your data remain independent of which browser you choose.</Step>
              </ol>
            </TabsContent>
          </Tabs>
        </div>

        <div className="rounded-lg border border-border/70 p-4">
          <p className="text-sm font-medium">Keep the daemon running</p>
          <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
            The app talks to Mediapump's local daemon. Start it at login so your queue, schedules, and channel checks keep working even when
            the app window is closed.
          </p>
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <code className="min-w-0 flex-1 overflow-x-auto rounded-md border border-border/70 bg-background/70 px-3 py-2 font-mono text-[11px] text-foreground">
              {command}
            </code>
            <Button variant="outline" size="sm" onClick={() => void copyCommand()}>
              {copied ? <Check /> : <Copy />} Copy
            </Button>
          </div>
          <p className="mt-2 text-[11px] leading-relaxed text-muted-foreground">
            On Linux this creates a systemd user service; on macOS a LaunchAgent; on Windows a sign-in task. You can remove it at any time
            with <code className="font-mono text-[10px]">uninstall-service</code>.
          </p>
        </div>

        <DialogFooter>
          <Button onClick={() => onOpenChange(false)}>Done</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
