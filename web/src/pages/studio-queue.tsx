import { Link } from "react-router-dom";
import { ArrowRightLeft, Clapperboard, Image as ImageIcon, Music2 } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { Button } from "@/components/ui/button";
import { StudioQueue } from "@/components/studio/studio-queue";
import { useSettings, useStudioCapabilities } from "@/hooks/use-api";

function ffmpegLabel(value: string | undefined): string {
  const first = value?.split("\n")[0]?.trim() ?? "";
  const version = first.match(/ffmpeg version\s+([^\s]+)/i)?.[1];
  return version ? `FFmpeg ${version}` : first || "Ready";
}

export default function StudioQueuePage() {
  const capabilities = useStudioCapabilities();
  const settings = useSettings().data?.settings;

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Studio"
        title="Processing queue"
        description="One persistent worker for conversions, images, frames, and project exports. Pause, resume, retry, reorder, and review completed files from the same place."
        actions={
          <>
            <Button asChild variant="outline" size="sm">
              <Link to="/converter">
                <ArrowRightLeft /> Universal Converter
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm">
              <Link to="/studio/image">
                <ImageIcon /> Image Studio
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm">
              <Link to="/studio/video">
                <Clapperboard /> Video Editor
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm">
              <Link to="/studio/audio">
                <Music2 /> Audio Editor
              </Link>
            </Button>
          </>
        }
      />

      <div className="mb-5 grid gap-3 sm:grid-cols-3">
        <div className="panel p-4">
          <p className="mono-label">Concurrency</p>
          <p className="mt-1 data-value text-2xl">{settings?.converter.concurrency ?? 2}</p>
          <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
            Jobs run in parallel up to the limit in Settings → Converter.
          </p>
        </div>
        <div className="panel p-4">
          <p className="mono-label">Processing engine</p>
          <p className="mt-1 text-sm font-medium">
            {capabilities.isError ? "Unavailable" : capabilities.isLoading ? "Checking…" : ffmpegLabel(capabilities.data?.ffmpeg)}
          </p>
          <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
            {capabilities.isError
              ? "Install mediapump-processor beside mediapumpd, then restart the daemon."
              : "Rust runs image processing, project renders, analysis, and the media operations FFmpeg needs."}
          </p>
        </div>
        <div className="panel p-4">
          <p className="mono-label">Destination</p>
          <p className="mt-1 truncate font-mono text-xs">{settings?.downloads.directory || "Download folder"}</p>
          <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
            Each job can still choose a custom folder and subfolder when it is created.
          </p>
        </div>
      </div>

      <StudioQueue />
    </div>
  );
}
