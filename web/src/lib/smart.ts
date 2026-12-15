import type { Format, SmartRule } from "@/types";
import { formatBytes } from "@/lib/format";

export interface SmartRecommendation {
  formatId: string;
  label: string;
  height: number;
  estimatedSize?: number;
  hasAudio: boolean;
  requiresConversion: boolean;
  underCap: boolean;
  explanation: string;
}

export function shortCodec(codec?: string): string {
  const c = (codec ?? "").toLowerCase();
  if (c.includes("h265") || c.includes("hevc")) return "H.265";
  if (c.startsWith("avc1") || c.includes("h264")) return "H.264";
  if (c.startsWith("vp9") || c.startsWith("vp09")) return "VP9";
  if (c.startsWith("vp8")) return "VP8";
  if (c.startsWith("av01")) return "AV1";
  if (c.startsWith("mp4a") || c.includes("aac")) return "AAC";
  if (c.startsWith("opus")) return "Opus";
  if (c.startsWith("vorbis")) return "Vorbis";
  if (c === "none" || c === "") return "";
  return codec ?? "";
}

export function formatEffectiveHeight(format: Format): number {
  const height = format.height ?? 0;
  const width = format.width ?? 0;
  if (height > 0 && width > 0) return Math.min(height, width);
  return height || width;
}

export function formatLabel(format: Format): string {
  const parts: string[] = [];
  const height = formatEffectiveHeight(format);
  if (height) parts.push(`${height}p`);
  if (format.ext) parts.push(format.ext.toUpperCase());
  const v = shortCodec(format.videoCodec);
  const a = shortCodec(format.audioCodec);
  if (v) parts.push(v);
  if (a) parts.push(a);
  if (!parts.length) parts.push(format.id);
  return parts.join(" · ");
}

export function formatSize(format: Format): number | undefined {
  return format.filesize || format.filesizeApprox || undefined;
}

export function isStoryboard(format: Format): boolean {
  return format.ext === "mhtml" || (format.note ?? "").toLowerCase().includes("storyboard") || format.id.startsWith("sb");
}

export function codecMatches(vcodec: string | undefined, wanted: string): boolean {
  const codec = (vcodec ?? "").toLowerCase();
  if (wanted === "h264") return codec.startsWith("avc1") || codec.includes("h264");
  if (wanted === "vp9") return codec.startsWith("vp9") || codec.startsWith("vp09");
  if (wanted === "av1") return codec.startsWith("av01");
  return true;
}

interface Candidate {
  formatId: string;
  height: number;
  fps: number;
  bitrate: number;
  size?: number;
  label: string;
  hasAudio: boolean;
  container: string;
  codec: string;
}

/**
 * Client-side mirror of the daemon's Smart Quality evaluation. It is used only
 * for the recommendation UI; the daemon re-evaluates the rule at download time.
 */
export function recommendSmart(formats: Format[] | undefined, rule: SmartRule | null | undefined): SmartRecommendation | null {
  if (!formats || !rule || !rule.enabled) return null;
  const candidates: Candidate[] = [];
  let bestAudio: Format | undefined;
  for (const f of formats) {
    if (!f.hasVideo || isStoryboard(f)) continue;
    if (f.hasAudio) {
      const size = formatSize(f);
      candidates.push({
        formatId: f.id,
        height: formatEffectiveHeight(f),
        fps: f.fps ?? 0,
        bitrate: f.totalBitrate ?? 0,
        size,
        label: formatLabel(f),
        hasAudio: true,
        container: (f.container || f.ext || "").toLowerCase(),
        codec: f.videoCodec ?? "",
      });
    }
  }
  for (const f of formats) {
    if (f.hasAudio && !f.hasVideo && !isStoryboard(f)) {
      const q = f.audioBitrate ?? f.totalBitrate ?? 0;
      const bestQ = bestAudio ? (bestAudio.audioBitrate ?? bestAudio.totalBitrate ?? 0) : -1;
      if (!bestAudio || q > bestQ) bestAudio = f;
    }
  }
  if (bestAudio) {
    const audioSize = formatSize(bestAudio);
    for (const f of formats) {
      if (!f.hasVideo || f.hasAudio || isStoryboard(f)) continue;
      const videoSize = formatSize(f);
      const size = videoSize !== undefined && audioSize !== undefined ? videoSize + audioSize : undefined;
      candidates.push({
        formatId: f.id,
        height: formatEffectiveHeight(f),
        fps: f.fps ?? 0,
        bitrate: f.totalBitrate ?? 0,
        size,
        label: `${formatLabel(f)} + ${formatLabel(bestAudio)}`,
        hasAudio: false,
        container: (f.container || f.ext || "").toLowerCase(),
        codec: f.videoCodec ?? "",
      });
    }
  }
  if (candidates.length === 0) return null;
  const capBytes = rule.maxFilesizeMB > 0 ? rule.maxFilesizeMB * 1024 * 1024 : Infinity;
  const eligible = candidates.filter((c) => {
    if (rule.maxHeight > 0 && c.height > rule.maxHeight) return false;
    if (rule.maxFilesizeMB > 0 && (c.size === undefined || c.size > capBytes)) return false;
    return true;
  });
  const underCap = eligible.length > 0;
  let pool = eligible;
  if (!underCap) {
    // Mirror the daemon: choose the smallest viable option, preferring candidates
    // that fit the height limit before dropping below it.
    const heightFiltered = candidates.filter((c) => !(rule.maxHeight > 0 && c.height > rule.maxHeight));
    const fallback = [...(heightFiltered.length ? heightFiltered : candidates)].sort((a, b) => {
      if (a.height !== b.height) return a.height - b.height;
      if (a.fps !== b.fps) return a.fps - b.fps;
      if (a.bitrate !== b.bitrate) return a.bitrate - b.bitrate;
      if (a.size === undefined && b.size === undefined) return 0;
      if (a.size === undefined) return 1;
      if (b.size === undefined) return -1;
      return a.size - b.size;
    });
    pool = fallback.length ? [fallback[0]] : [];
  }
  const preference = (c: Candidate) => {
    let score = 0;
    if (rule.preferredCodec && rule.preferredCodec !== "any" && codecMatches(c.codec, rule.preferredCodec)) score += 2;
    if (rule.preferredContainer && rule.preferredContainer !== "original" && c.container === rule.preferredContainer) score += 2;
    return score;
  };
  pool = [...pool].sort((a, b) => {
    const pref = preference(b) - preference(a);
    if (pref !== 0) return pref;
    if (a.height !== b.height) return b.height - a.height;
    if (a.fps !== b.fps) return b.fps - a.fps;
    if (a.bitrate !== b.bitrate) return b.bitrate - a.bitrate;
    if (a.size === undefined && b.size === undefined) return 0;
    if (a.size === undefined) return 1;
    if (b.size === undefined) return -1;
    return b.size - a.size;
  });
  const pick = pool[0];
  const container = rule.preferredContainer && rule.preferredContainer !== "original" ? rule.preferredContainer : "";
  const explanation = underCap
    ? "Highest-quality source that fits your Smart rule."
    : rule.maxFilesizeMB > 0
      ? `Nothing fit under ${rule.maxFilesizeMB} MB, so Mediapump will fall back to the smallest viable format.`
      : "No format matched the Smart rule; the daemon will pick a compatible fallback.";
  return {
    formatId: pick.formatId,
    label: pick.label,
    height: pick.height,
    estimatedSize: pick.size,
    hasAudio: pick.hasAudio,
    requiresConversion: Boolean(container && pick.container && container !== pick.container),
    underCap,
    explanation,
  };
}

export function estimateForQuality(
  formats: Format[] | undefined,
  height: number | 0 | "best",
): { size?: number; label: string; count: number } {
  if (!formats) return { count: 0, label: "No formats" };
  const maxHeight = height === "best" ? Infinity : height || Infinity;
  const allVideos = formats.filter((f) => f.hasVideo && !isStoryboard(f));
  const underCap = allVideos.filter((f) => formatEffectiveHeight(f) <= maxHeight);
  const aboveCap = maxHeight !== Infinity && allVideos.length > 0 && underCap.length === 0;
  const videos = underCap.length > 0 ? underCap : allVideos;
  if (videos.length === 0) return { count: 0, label: "No matching format" };
  const best = [...videos].sort((a, b) => {
    const ah = formatEffectiveHeight(a);
    const bh = formatEffectiveHeight(b);
    if (aboveCap) {
      if (ah !== bh) return ah - bh;
      if ((a.fps ?? 0) !== (b.fps ?? 0)) return (b.fps ?? 0) - (a.fps ?? 0);
      return (b.totalBitrate ?? 0) - (a.totalBitrate ?? 0);
    }
    if (ah !== bh) return bh - ah;
    return (b.fps ?? 0) - (a.fps ?? 0);
  })[0];
  let size = formatSize(best);
  if (!best.hasAudio) {
    const audio = [...formats].filter((f) => f.hasAudio && !f.hasVideo).sort((a, b) => (b.audioBitrate ?? 0) - (a.audioBitrate ?? 0))[0];
    const audioSize = audio ? formatSize(audio) : undefined;
    size = size !== undefined && audioSize !== undefined ? size + audioSize : undefined;
  }
  const label = height === "best" ? "Best available" : aboveCap ? `Above ${maxHeight}p cap` : `${maxHeight}p`;
  return { size, label: `${label} · ${size ? `~${formatBytes(size)}` : "size unknown"}`, count: videos.length };
}
