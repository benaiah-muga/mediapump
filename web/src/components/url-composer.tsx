import * as React from "react";
import { ArrowRight, ClipboardPaste, Link2, X } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { useSettings } from "@/hooks/use-api";
import { extractUrls } from "@/lib/urls";
import { useReview } from "@/providers/review";

export function UrlComposer() {
  const { openReview } = useReview();
  const { data: settingsData } = useSettings();
  const [value, setValue] = React.useState("");
  const [suggestion, setSuggestion] = React.useState<string | null>(null);
  const textareaRef = React.useRef<HTMLTextAreaElement>(null);
  const valueRef = React.useRef(value);
  const dismissedRef = React.useRef<string | null>(null);
  valueRef.current = value;

  const clipboardWatch = settingsData?.settings.general.clipboardWatch ?? false;

  React.useEffect(() => {
    const focus = () => {
      textareaRef.current?.focus();
      textareaRef.current?.scrollIntoView({ block: "center", behavior: "smooth" });
    };
    window.addEventListener("mediapump:focus-url", focus);
    return () => window.removeEventListener("mediapump:focus-url", focus);
  }, []);

  React.useEffect(() => {
    if (!clipboardWatch) {
      setSuggestion(null);
      return;
    }
    let cancelled = false;
    const check = async () => {
      try {
        if (!navigator.permissions?.query || !navigator.clipboard?.readText) return;
        const permission = await navigator.permissions.query({ name: "clipboard-read" as PermissionName });
        if (permission.state !== "granted") return;
        const text = await navigator.clipboard.readText();
        const link = extractUrls(text)[0] ?? null;
        if (cancelled || !link) return;
        if (link === valueRef.current.trim() || link === dismissedRef.current) return;
        setSuggestion(link);
      } catch {
        // Clipboard access is optional. If the browser or permission denies it, stay silent.
      }
    };
    void check();
    window.addEventListener("focus", check);
    return () => {
      cancelled = true;
      window.removeEventListener("focus", check);
    };
  }, [clipboardWatch]);

  const submit = () => {
    if (!openReview(value)) {
      toast.error("That doesn't look like a media link", {
        description:
          "Paste a YouTube video, playlist, channel, or Shorts URL. You can include several links separated by spaces or new lines.",
      });
      textareaRef.current?.focus();
      return;
    }
    setValue("");
    setSuggestion(null);
  };

  const pasteFromClipboard = async () => {
    try {
      const text = await navigator.clipboard.readText();
      if (!text.trim()) {
        toast.error("Your clipboard is empty");
        return;
      }
      setValue((previous) => (previous.trim() ? `${previous.trim()}\n${text.trim()}` : text.trim()));
      setSuggestion(null);
      textareaRef.current?.focus();
    } catch {
      toast.error("Clipboard access was blocked", { description: "Use Ctrl+V or ⌘V to paste into the field instead." });
      textareaRef.current?.focus();
    }
  };

  return (
    <div className="flex h-full min-w-0 flex-1 flex-col">
      <form
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
      >
        <label htmlFor="url-composer" className="mono-label mb-2 block">
          Media link
        </label>
        <div className="rounded-lg border border-border bg-background/85 shadow-sm transition-[border-color,box-shadow] focus-within:border-brand/60 focus-within:ring-2 focus-within:ring-brand/15">
          <textarea
            id="url-composer"
            ref={textareaRef}
            rows={1}
            value={value}
            onChange={(event) => {
              setValue(event.target.value);
              if (suggestion && event.target.value.includes(suggestion)) setSuggestion(null);
            }}
            onKeyDown={(event) => {
              if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
                event.preventDefault();
                submit();
              }
            }}
            placeholder="Paste a YouTube link, playlist, channel, or Shorts URL…"
            aria-describedby="url-composer-hint"
            spellCheck={false}
            autoCapitalize="none"
            autoCorrect="off"
            className="block min-h-[72px] w-full resize-none rounded-lg border-0 bg-transparent px-4 pb-3 pt-3.5 text-[15px] leading-relaxed text-foreground outline-none placeholder:text-muted-foreground/55 sm:min-h-[84px] sm:text-base [field-sizing:content] [&:focus-visible]:outline-none"
          />
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border/60 px-3 py-2.5">
            <div className="flex min-w-0 items-center gap-1.5">
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => void pasteFromClipboard()}
                className="h-8 gap-1.5 px-2 text-xs text-muted-foreground hover:text-foreground"
              >
                <ClipboardPaste className="size-3.5" /> Paste
              </Button>
              <span className="hidden items-center gap-1.5 truncate font-mono text-[9.5px] uppercase tracking-[0.1em] text-muted-foreground/80 sm:inline-flex">
                <Link2 className="size-3" /> videos · playlists · channels · shorts
              </span>
            </div>
            <Button type="submit" variant="brand" size="sm" className="h-8 gap-1.5 px-3">
              Review <ArrowRight className="size-3.5" />
            </Button>
          </div>
        </div>
        <p id="url-composer-hint" className="mt-2.5 text-xs leading-relaxed text-muted-foreground">
          Paste several links at once. Press{" "}
          <kbd className="rounded border border-border bg-muted/60 px-1 py-0.5 font-mono text-[10px] text-foreground">Enter</kbd> to inspect
          before anything downloads.
        </p>
      </form>

      {suggestion && (
        <div className="mt-3 flex items-center gap-2 rounded-md border border-brand/25 bg-brand/[0.055] px-3 py-2 text-xs">
          <span className="mono-label shrink-0 text-brand">Clipboard</span>
          <span className="min-w-0 flex-1 truncate font-mono text-[10.5px] text-muted-foreground" title={suggestion}>
            {suggestion}
          </span>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="h-7 px-2 text-xs text-brand hover:text-foreground"
            onClick={() => {
              setValue(suggestion);
              setSuggestion(null);
              textareaRef.current?.focus();
            }}
          >
            Use link
          </Button>
          <Button
            type="button"
            size="iconSm"
            variant="ghost"
            aria-label="Dismiss clipboard suggestion"
            className="size-7 text-muted-foreground"
            onClick={() => {
              dismissedRef.current = suggestion;
              setSuggestion(null);
            }}
          >
            <X className="size-3.5" />
          </Button>
        </div>
      )}
    </div>
  );
}
