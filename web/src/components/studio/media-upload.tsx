import * as React from "react";
import { Loader2, Upload } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ApiError, uploadStudioFiles } from "@/api";
import { Button } from "@/components/ui/button";
import { NativeProgress } from "@/components/ui/native-progress";
import { cn } from "@/lib/utils";
import type { LibraryFile } from "@/types";

interface MediaUploadProps {
  onUploaded?: (files: LibraryFile[]) => void;
  accept?: string;
  label?: string;
  description?: string;
  compact?: boolean;
  className?: string;
}

const DEFAULT_ACCEPT = "video/*,audio/*,image/*";

export function MediaUpload({
  onUploaded,
  accept = DEFAULT_ACCEPT,
  label = "Import files",
  description = "Add video, audio, or images from this computer. Files are copied into Mediapump's import folder and indexed locally.",
  compact = false,
  className,
}: MediaUploadProps) {
  const queryClient = useQueryClient();
  const inputRef = React.useRef<HTMLInputElement>(null);
  const [busy, setBusy] = React.useState(false);
  const [progress, setProgress] = React.useState<number | undefined>(undefined);
  const [error, setError] = React.useState("");
  const [dragging, setDragging] = React.useState(false);

  const upload = async (files: File[]) => {
    if (files.length === 0 || busy) return;
    setBusy(true);
    setError("");
    setProgress(0);
    try {
      const response = await uploadStudioFiles(files, (fraction) => setProgress(fraction * 100));
      setProgress(100);
      const imported = response.items ?? [];
      toast.success(`${imported.length} file${imported.length === 1 ? "" : "s"} imported`, {
        description: imported.length > 0 ? imported[0].title : undefined,
      });
      await queryClient.invalidateQueries({ queryKey: ["library"] });
      await queryClient.invalidateQueries({ queryKey: ["files"] });
      await queryClient.invalidateQueries({ queryKey: ["storage"] });
      onUploaded?.(imported);
    } catch (caught) {
      const message = caught instanceof ApiError ? caught.message : "The daemon didn't accept the upload.";
      setError(message);
      toast.error("Couldn't import those files", { description: message });
    } finally {
      setBusy(false);
      setProgress(undefined);
      if (inputRef.current) inputRef.current.value = "";
    }
  };

  const handleFiles = (files: FileList | null) => {
    if (!files) return;
    void upload(Array.from(files));
  };

  return (
    <div className={cn("space-y-2", className)}>
      <input
        ref={inputRef}
        type="file"
        multiple
        accept={accept}
        className="sr-only"
        onChange={(event) => handleFiles(event.target.files)}
        aria-label={label}
      />
      <div
        className={cn(
          "rounded-lg border border-dashed p-3 transition-colors",
          dragging ? "border-brand bg-brand/[0.06]" : "border-border/80 bg-background/35",
          compact && "p-2.5",
        )}
        onDragOver={(event) => {
          event.preventDefault();
          setDragging(true);
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={(event) => {
          event.preventDefault();
          setDragging(false);
          if (busy) return;
          void upload(Array.from(event.dataTransfer.files));
        }}
      >
        <div className={cn("flex flex-wrap items-center gap-3", compact && "gap-2")}>
          <Button
            type="button"
            variant="outline"
            size={compact ? "sm" : "default"}
            onClick={() => inputRef.current?.click()}
            disabled={busy}
          >
            {busy ? <Loader2 className="animate-spin" /> : <Upload />}
            {busy ? "Importing" : label}
          </Button>
          <p className={cn("min-w-0 flex-1 text-[11px] leading-relaxed text-muted-foreground", compact && "text-[10.5px]")}>
            {description}
          </p>
        </div>
        {busy && (
          <div className="mt-3 space-y-1.5">
            <NativeProgress value={progress} label="Import progress" />
            <p className="font-mono text-[10px] text-muted-foreground" role="status">
              Uploading {progress !== undefined ? `${Math.round(progress)}%` : "files"} to the local daemon
            </p>
          </div>
        )}
        {error && (
          <p role="alert" className="mt-2 text-[11px] leading-relaxed text-destructive">
            {error}
          </p>
        )}
      </div>
    </div>
  );
}
