import * as React from "react";
import { Loader2, TriangleAlert } from "lucide-react";
import { libraryStreamUrl } from "@/api";
import type { ImageConfig } from "@/lib/studio";
import type { LibraryFile } from "@/types";

const MAX_PREVIEW_WIDTH = 1100;
const MAX_PREVIEW_HEIGHT = 680;
const FONT_FAMILIES: Record<string, string> = {
  sans: '"Instrument Sans Variable", ui-sans-serif, sans-serif',
  serif: '"Bricolage Grotesque Variable", ui-serif, serif',
  mono: '"JetBrains Mono Variable", ui-monospace, monospace',
};

interface PreviewSize {
  width: number;
  height: number;
}

function parseColor(value: string | undefined, fallback: [number, number, number, number]): [number, number, number, number] {
  const raw = (value ?? "").trim().toLowerCase();
  if (!raw) return fallback;
  if (raw === "white") return [255, 255, 255, 255];
  if (raw === "black") return [0, 0, 0, 255];
  if (raw === "transparent") return [0, 0, 0, 0];
  const hex = raw.replace(/^#/, "");
  if (hex.length !== 6 && hex.length !== 8) return fallback;
  const parse = (start: number, end: number) => parseInt(hex.slice(start, end), 16);
  return [parse(0, 2), parse(2, 4), parse(4, 6), hex.length === 8 ? parse(6, 8) : 255];
}

function rgba(color: [number, number, number, number], opacity = 1): string {
  return `rgba(${color[0]}, ${color[1]}, ${color[2]}, ${(color[3] / 255) * opacity})`;
}

function rotateSize(width: number, height: number, degrees: number): { width: number; height: number } {
  const normalized = ((degrees % 360) + 360) % 360;
  if (Math.abs(normalized) < 0.001 || Math.abs(normalized - 180) < 0.001) return { width, height };
  if (Math.abs(normalized - 90) < 0.001 || Math.abs(normalized - 270) < 0.001) return { width: height, height: width };
  const radians = (normalized * Math.PI) / 180;
  const sin = Math.abs(Math.sin(radians));
  const cos = Math.abs(Math.cos(radians));
  return { width: Math.ceil(width * cos + height * sin), height: Math.ceil(width * sin + height * cos) };
}

function resizeSize(width: number, height: number, config: ImageConfig): { width: number; height: number } {
  let w = width;
  let h = height;
  if (config.percent && config.percent > 0) {
    const factor = config.percent / 100;
    return { width: Math.max(1, Math.round(w * factor)), height: Math.max(1, Math.round(h * factor)) };
  }
  const targetW = config.width && config.width > 0 ? config.width : undefined;
  const targetH = config.height && config.height > 0 ? config.height : undefined;
  if (!targetW && !targetH) return { width: w, height: h };
  if (config.resizeMode === "stretch") {
    return { width: targetW ?? w, height: targetH ?? h };
  }
  const scale =
    config.resizeMode === "fill"
      ? Math.max(targetW ? targetW / w : 0, targetH ? targetH / h : 0)
      : Math.min(targetW ? targetW / w : Number.POSITIVE_INFINITY, targetH ? targetH / h : Number.POSITIVE_INFINITY);
  if (!Number.isFinite(scale)) return { width: w, height: h };
  w = Math.max(1, Math.round(w * scale));
  h = Math.max(1, Math.round(h * scale));
  if (config.resizeMode === "fill" && targetW && targetH) {
    return { width: targetW, height: targetH };
  }
  return { width: w, height: h };
}

export function imageOutputSize(sourceWidth: number, sourceHeight: number, config: ImageConfig): PreviewSize {
  let width = sourceWidth || 1;
  let height = sourceHeight || 1;
  if (config.crop && config.crop.width > 0 && config.crop.height > 0) {
    width = Math.max(1, Math.ceil(width * Math.min(1, config.crop.width)));
    height = Math.max(1, Math.ceil(height * Math.min(1, config.crop.height)));
  }
  const resized = resizeSize(width, height, config);
  const rotated = rotateSize(resized.width, resized.height, config.rotate);
  const frame = config.borderWidth * 2 + config.padding * 2;
  return { width: rotated.width + frame, height: rotated.height + frame };
}

function loadImage(url: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const image = new Image();
    image.decoding = "async";
    image.onload = () => resolve(image);
    image.onerror = () => reject(new Error("The image could not be loaded for the preview."));
    image.src = url;
  });
}

function roundedRectPath(context: CanvasRenderingContext2D, width: number, height: number, radius: number) {
  const r = Math.max(0, Math.min(radius, width / 2, height / 2));
  context.beginPath();
  context.moveTo(r, 0);
  context.lineTo(width - r, 0);
  context.quadraticCurveTo(width, 0, width, r);
  context.lineTo(width, height - r);
  context.quadraticCurveTo(width, height, width - r, height);
  context.lineTo(r, height);
  context.quadraticCurveTo(0, height, 0, height - r);
  context.lineTo(0, r);
  context.quadraticCurveTo(0, 0, r, 0);
  context.closePath();
}

function drawPreview(
  canvas: HTMLCanvasElement,
  source: HTMLImageElement,
  watermark: HTMLImageElement | null,
  config: ImageConfig,
  scale: number,
): PreviewSize {
  const sourceWidth = source.naturalWidth || 1;
  const sourceHeight = source.naturalHeight || 1;
  const crop = config.crop && config.crop.width > 0 && config.crop.height > 0 ? config.crop : null;
  const cropX = crop ? Math.min(1, Math.max(0, config.crop?.x ?? 0)) * sourceWidth : 0;
  const cropY = crop ? Math.min(1, Math.max(0, config.crop?.y ?? 0)) * sourceHeight : 0;
  const cropW = crop ? Math.max(1, Math.min(1, crop.width) * sourceWidth) : sourceWidth;
  const cropH = crop ? Math.max(1, Math.min(1, crop.height) * sourceHeight) : sourceHeight;
  const resized = resizeSize(cropW, cropH, config);
  let drawX = cropX;
  let drawY = cropY;
  let drawW = cropW;
  let drawH = cropH;
  if (config.resizeMode === "fill" && !config.percent && config.width && config.width > 0 && config.height && config.height > 0) {
    const targetAspect = config.width / config.height;
    if (drawW / drawH > targetAspect) {
      drawW = Math.max(1, drawH * targetAspect);
      drawX += (cropW - drawW) / 2;
    } else {
      drawH = Math.max(1, drawW / targetAspect);
      drawY += (cropH - drawH) / 2;
    }
  }
  const scaledW = Math.max(1, Math.round(resized.width * scale));
  const scaledH = Math.max(1, Math.round(resized.height * scale));

  const sourceCanvas = document.createElement("canvas");
  sourceCanvas.width = scaledW;
  sourceCanvas.height = scaledH;
  const sourceContext = sourceCanvas.getContext("2d");
  if (!sourceContext) throw new Error("Canvas is not available in this browser.");
  const filters = [
    `brightness(${Math.max(0, 1 + config.brightness / 100)})`,
    `contrast(${Math.max(0, config.contrast)})`,
    `saturate(${Math.max(0, config.saturation)})`,
    config.blur > 0 ? `blur(${config.blur * scale}px)` : "",
    config.grayscale ? "grayscale(1)" : "",
    config.sepia ? "sepia(1)" : "",
  ].filter(Boolean);
  sourceContext.filter = filters.join(" ");
  sourceContext.imageSmoothingEnabled = true;
  sourceContext.imageSmoothingQuality = "high";
  sourceContext.drawImage(source, drawX, drawY, drawW, drawH, 0, 0, scaledW, scaledH);
  sourceContext.filter = "none";

  const rotated = rotateSize(resized.width, resized.height, config.rotate);
  const rotatedCanvas = document.createElement("canvas");
  rotatedCanvas.width = Math.max(1, Math.round(rotated.width * scale));
  rotatedCanvas.height = Math.max(1, Math.round(rotated.height * scale));
  const rotatedContext = rotatedCanvas.getContext("2d");
  if (!rotatedContext) throw new Error("Canvas is not available in this browser.");
  rotatedContext.translate(rotatedCanvas.width / 2, rotatedCanvas.height / 2);
  rotatedContext.rotate((config.rotate * Math.PI) / 180);
  rotatedContext.scale(config.flipHorizontal ? -1 : 1, config.flipVertical ? -1 : 1);
  rotatedContext.drawImage(sourceCanvas, -sourceCanvas.width / 2, -sourceCanvas.height / 2);

  let imageCanvas = rotatedCanvas;
  if (config.cornerRadius > 0) {
    const clipped = document.createElement("canvas");
    clipped.width = rotatedCanvas.width;
    clipped.height = rotatedCanvas.height;
    const clippedContext = clipped.getContext("2d");
    if (clippedContext) {
      roundedRectPath(clippedContext, clipped.width, clipped.height, config.cornerRadius * scale);
      clippedContext.clip();
      clippedContext.drawImage(rotatedCanvas, 0, 0);
      imageCanvas = clipped;
    }
  }

  const outputWidth = Math.max(1, Math.round((rotated.width + config.borderWidth * 2 + config.padding * 2) * scale));
  const outputHeight = Math.max(1, Math.round((rotated.height + config.borderWidth * 2 + config.padding * 2) * scale));
  canvas.width = outputWidth;
  canvas.height = outputHeight;
  const context = canvas.getContext("2d");
  if (!context) throw new Error("Canvas is not available in this browser.");
  const flatten = ["jpg", "jpeg", "bmp"].includes(config.outputFormat.toLowerCase());
  const fallbackBackground: [number, number, number, number] = flatten ? [255, 255, 255, 255] : [0, 0, 0, 0];
  const background = parseColor(config.background, fallbackBackground);
  const border = parseColor(config.borderColor, [255, 255, 255, 255]);
  context.clearRect(0, 0, outputWidth, outputHeight);
  if (config.borderWidth > 0) {
    context.fillStyle = rgba(border);
    context.fillRect(0, 0, outputWidth, outputHeight);
    const innerWidth = outputWidth - config.borderWidth * 2 * scale;
    const innerHeight = outputHeight - config.borderWidth * 2 * scale;
    context.fillStyle = rgba(background);
    context.fillRect(config.borderWidth * scale, config.borderWidth * scale, Math.max(0, innerWidth), Math.max(0, innerHeight));
  } else {
    context.fillStyle = rgba(background);
    context.fillRect(0, 0, outputWidth, outputHeight);
  }
  context.drawImage(imageCanvas, (config.borderWidth + config.padding) * scale, (config.borderWidth + config.padding) * scale);

  const finalWidth = rotated.width + config.borderWidth * 2 + config.padding * 2;
  const finalHeight = rotated.height + config.borderWidth * 2 + config.padding * 2;
  for (const text of config.texts) {
    if (!text.text.trim()) continue;
    const size = Math.max(4, text.size) * scale;
    context.font = `500 ${size}px ${FONT_FAMILIES[text.font] ?? FONT_FAMILIES.sans}`;
    context.textBaseline = "top";
    const lines = text.text.split("\n");
    const lineHeight = Math.max(4, text.size) * 1.22 * scale;
    const widths = lines.map((line) => context.measureText(line).width);
    const maxWidth = Math.max(0, ...widths);
    const anchorX = text.x * outputWidth;
    const anchorY = text.y * outputHeight;
    const startX = text.align === "center" ? anchorX - maxWidth / 2 : text.align === "right" ? anchorX - maxWidth : anchorX;
    const opacity = text.opacity ?? 1;
    if (text.background && text.padding && text.padding > 0) {
      context.fillStyle = rgba(parseColor(text.background, [0, 0, 0, 128]));
      context.fillRect(
        startX - text.padding * scale,
        anchorY - text.padding * scale,
        maxWidth + text.padding * 2 * scale,
        lineHeight * lines.length + text.padding * 2 * scale,
      );
    }
    context.fillStyle = rgba(parseColor(text.color, [255, 255, 255, 255]), opacity);
    lines.forEach((line, index) => {
      const x = text.align === "center" ? anchorX - widths[index] / 2 : text.align === "right" ? anchorX - widths[index] : anchorX;
      context.fillText(line, x, anchorY + index * lineHeight);
    });
  }
  if (watermark && config.watermark?.fileId) {
    const fraction = config.watermark.width > 0 ? config.watermark.width : 0.2;
    const width = Math.max(1, Math.round(outputWidth * Math.min(1, fraction)));
    const height = Math.max(1, Math.round((watermark.naturalHeight / Math.max(1, watermark.naturalWidth)) * width));
    context.globalAlpha = config.watermark.opacity ?? 1;
    context.drawImage(watermark, config.watermark.x * outputWidth, config.watermark.y * outputHeight, width, height);
    context.globalAlpha = 1;
  }
  return { width: finalWidth, height: finalHeight };
}

interface ImagePreviewProps {
  file: LibraryFile | null;
  watermark?: LibraryFile | null;
  config: ImageConfig;
  onOutputSize?: (size: PreviewSize) => void;
}

export function ImagePreview({ file, watermark, config, onOutputSize }: ImagePreviewProps) {
  const canvasRef = React.useRef<HTMLCanvasElement>(null);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState("");
  const [size, setSize] = React.useState<PreviewSize | null>(null);

  React.useEffect(() => {
    let cancelled = false;
    if (!file) {
      setLoading(false);
      setError("");
      setSize(null);
      return;
    }
    setLoading(true);
    setError("");
    Promise.all([loadImage(libraryStreamUrl(file.id)), watermark ? loadImage(libraryStreamUrl(watermark.id)) : Promise.resolve(null)])
      .then(([source, watermarkImage]) => {
        if (cancelled) return;
        const canvas = canvasRef.current;
        if (!canvas) return;
        const output = imageOutputSize(source.naturalWidth || 1, source.naturalHeight || 1, config);
        const scale = Math.min(1, MAX_PREVIEW_WIDTH / output.width, MAX_PREVIEW_HEIGHT / output.height);
        const actual = drawPreview(canvas, source, watermarkImage, config, scale);
        const result = { width: actual.width, height: actual.height };
        setSize(result);
        onOutputSize?.(result);
      })
      .catch((caught: unknown) => {
        if (!cancelled) setError(caught instanceof Error ? caught.message : "The preview could not be drawn.");
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [config, file, onOutputSize, watermark]);

  if (!file) {
    return (
      <div className="flex min-h-[320px] items-center justify-center rounded-lg border border-dashed border-border/80 p-8 text-center text-sm text-muted-foreground">
        Choose an image from the bin or import one to start previewing edits.
      </div>
    );
  }

  return (
    <div className="space-y-2">
      <div className="studio-canvas-checker relative flex min-h-[240px] max-h-[68vh] items-center justify-center overflow-hidden rounded-lg border border-border/80 p-2">
        <canvas
          ref={canvasRef}
          role="img"
          aria-label={`Live preview of ${file.title} with ${config.texts.length} text overlay${config.texts.length === 1 ? "" : "s"}`}
          className="block h-auto max-h-[66vh] w-auto max-w-full"
        />
        {loading && (
          <div className="absolute inset-0 flex items-center justify-center bg-background/50 backdrop-blur-[1px]" role="status">
            <span className="inline-flex items-center gap-2 rounded-md border border-border bg-popover px-3 py-2 text-xs text-muted-foreground shadow-float">
              <Loader2 className="size-3.5 animate-spin" /> Redrawing preview
            </span>
          </div>
        )}
      </div>
      {error && (
        <p
          role="alert"
          className="flex items-start gap-2 rounded-md border border-warning/30 bg-warning/[0.06] px-3 py-2 text-xs text-muted-foreground"
        >
          <TriangleAlert className="mt-0.5 size-3.5 shrink-0 text-warning" /> {error}
        </p>
      )}
      {size && (
        <p className="text-right font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
          {Math.round(size.width)} × {Math.round(size.height)} px
        </p>
      )}
    </div>
  );
}
