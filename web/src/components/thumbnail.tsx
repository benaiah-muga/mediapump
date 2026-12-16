import * as React from "react";
import { Film, Image as ImageIcon, ImageOff, Music2 } from "lucide-react";
import { cn } from "@/lib/utils";

interface ThumbnailProps {
  src?: string;
  alt: string;
  className?: string;
  kind?: "video" | "audio" | "image" | "any";
  rounded?: boolean;
  eager?: boolean;
}

/**
 * Thumbnail with a designed fallback and lazy loading for offscreen images.
 * Remote images are passed through the local /api/v1/image proxy by callers.
 */
export function Thumbnail({ src, alt, className, kind = "video", rounded = true, eager = false }: ThumbnailProps) {
  const [failed, setFailed] = React.useState(false);
  const Icon = kind === "audio" ? Music2 : kind === "image" ? (failed && src ? ImageOff : ImageIcon) : failed && src ? ImageOff : Film;
  React.useEffect(() => setFailed(false), [src]);

  return (
    <div
      className={cn(
        "relative isolate flex aspect-video w-full shrink-0 items-center justify-center overflow-hidden bg-muted",
        rounded && "rounded-md",
        className,
      )}
    >
      <div className="surface-noise absolute inset-0 opacity-70" aria-hidden="true" />
      <Icon className="relative size-6 text-muted-foreground/45" aria-hidden="true" />
      {src && !failed && (
        <img
          src={src}
          alt={alt}
          loading={eager ? undefined : "lazy"}
          decoding="async"
          className="absolute inset-0 size-full object-cover"
          onError={() => setFailed(true)}
          referrerPolicy="no-referrer"
        />
      )}
    </div>
  );
}
