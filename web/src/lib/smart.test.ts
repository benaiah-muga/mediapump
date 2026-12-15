import { describe, expect, it } from "vitest";
import {
  codecMatches,
  estimateForQuality,
  formatEffectiveHeight,
  formatLabel,
  formatSize,
  isStoryboard,
  recommendSmart,
  shortCodec,
} from "@/lib/smart";
import type { Format, SmartRule } from "@/types";

const MB = 1024 * 1024;
const formats: Format[] = [
  {
    id: "140",
    ext: "m4a",
    container: "m4a",
    audioCodec: "mp4a.40.2",
    hasAudio: true,
    hasVideo: false,
    audioBitrate: 128,
    totalBitrate: 128,
    filesize: 5 * MB,
  },
  {
    id: "22",
    ext: "mp4",
    container: "mp4",
    videoCodec: "avc1.64001F",
    audioCodec: "mp4a.40.2",
    height: 720,
    fps: 30,
    hasAudio: true,
    hasVideo: true,
    totalBitrate: 1500,
    filesize: 50 * MB,
  },
  {
    id: "137",
    ext: "mp4",
    container: "mp4",
    videoCodec: "avc1.640028",
    audioCodec: "none",
    height: 1080,
    fps: 30,
    hasAudio: false,
    hasVideo: true,
    totalBitrate: 4500,
    filesize: 90 * MB,
  },
  {
    id: "248",
    ext: "webm",
    container: "webm",
    videoCodec: "vp9",
    audioCodec: "none",
    height: 1440,
    fps: 30,
    hasAudio: false,
    hasVideo: true,
    totalBitrate: 6000,
    filesize: 120 * MB,
  },
  { id: "sb0", ext: "mhtml", note: "storyboard", hasAudio: false, hasVideo: true, height: 1080 },
];

const rule = (patch: Partial<SmartRule> = {}): SmartRule => ({
  enabled: true,
  maxFilesizeMB: 100,
  maxHeight: 1080,
  preferredCodec: "h264",
  preferredContainer: "mp4",
  ...patch,
});

describe("format descriptions", () => {
  it("shortens codecs and labels formats", () => {
    expect(shortCodec("avc1.64001F")).toBe("H.264");
    expect(shortCodec("vp09.00.10.08")).toBe("VP9");
    expect(shortCodec("av01.0.04M.08")).toBe("AV1");
    expect(shortCodec("mp4a.40.2")).toBe("AAC");
    expect(shortCodec("h265_hvc1")).toBe("H.265");
    expect(shortCodec("none")).toBe("");
    expect(shortCodec(undefined)).toBe("");
    expect(codecMatches("avc1.64001F", "h264")).toBe(true);
    expect(codecMatches("vp9", "h264")).toBe(false);
    expect(codecMatches("anything", "any")).toBe(true);
    expect(formatLabel(formats[2])).toBe("1080p · MP4 · H.264");
    expect(formatLabel(formats[0])).toBe("M4A · AAC");
    const portrait: Format = { id: "vertical", ext: "mp4", width: 576, height: 1024, hasVideo: true, hasAudio: true };
    expect(formatEffectiveHeight(portrait)).toBe(576);
    expect(formatLabel(portrait)).toBe("576p · MP4");
  });

  it("recognizes storyboards and sizes", () => {
    expect(isStoryboard(formats[4])).toBe(true);
    expect(isStoryboard({ id: "137", ext: "mp4", hasVideo: true, hasAudio: false, note: "some Storyboard" })).toBe(true);
    expect(isStoryboard(formats[2])).toBe(false);
    expect(formatSize(formats[2])).toBe(90 * MB);
    expect(formatSize({ id: "x", ext: "mp4", hasVideo: true, hasAudio: false, filesizeApprox: 2048 })).toBe(2048);
    expect(formatSize({ id: "x", ext: "mp4", hasVideo: true, hasAudio: false })).toBeUndefined();
  });
});

describe("recommendSmart", () => {
  it("returns the highest-quality eligible source", () => {
    const pick = recommendSmart(formats, rule());
    expect(pick).not.toBeNull();
    expect(pick).toMatchObject({ formatId: "137", height: 1080, underCap: true, hasAudio: false, requiresConversion: false });
    expect(pick?.label).toContain("+");
    expect(pick?.estimatedSize).toBe(95 * MB);
    expect(pick?.explanation).toContain("Highest-quality");
  });

  it("honors codec and container preferences like the daemon", () => {
    const pick = recommendSmart(formats, rule({ maxFilesizeMB: 130, maxHeight: 0, preferredCodec: "vp9", preferredContainer: "webm" }));
    expect(pick?.formatId).toBe("248");
    expect(pick?.height).toBe(1440);
    expect(pick?.underCap).toBe(true);
    expect(pick?.requiresConversion).toBe(false);
  });

  it("falls back to the smallest viable option when nothing fits", () => {
    const pick = recommendSmart(formats, rule({ maxFilesizeMB: 40, preferredCodec: "any", preferredContainer: "mp4" }));
    expect(pick).not.toBeNull();
    expect(pick?.formatId).toBe("22");
    expect(pick?.underCap).toBe(false);
    expect(pick?.explanation).toContain("40 MB");
  });

  it("applies the height limit before preference", () => {
    const pick = recommendSmart(formats, rule({ maxFilesizeMB: 500, maxHeight: 720 }));
    expect(pick?.formatId).toBe("22");
    expect(pick?.height).toBe(720);
    expect(pick?.underCap).toBe(true);
  });

  it("returns null when disabled, empty, or without matching video", () => {
    expect(recommendSmart(formats, rule({ enabled: false }))).toBeNull();
    expect(recommendSmart([], rule())).toBeNull();
    expect(recommendSmart([formats[0]], rule())).toBeNull();
    expect(recommendSmart(formats, null)).toBeNull();
  });

  it("ignores storyboard candidates", () => {
    const onlyStoryboard: Format[] = [{ id: "sb0", ext: "mhtml", note: "storyboard", hasVideo: true, hasAudio: false, height: 2160 }];
    expect(recommendSmart(onlyStoryboard, rule({ maxHeight: 0, maxFilesizeMB: 0 }))).toBeNull();
  });

  it("uses the short side of portrait video for the height limit", () => {
    const portrait: Format[] = [
      {
        id: "v576",
        ext: "mp4",
        container: "mp4",
        videoCodec: "avc1.64001F",
        audioCodec: "mp4a.40.2",
        width: 576,
        height: 1024,
        hasVideo: true,
        hasAudio: true,
        totalBitrate: 1500,
        filesize: 5 * MB,
      },
      {
        id: "v1080",
        ext: "mp4",
        container: "mp4",
        videoCodec: "avc1.640028",
        audioCodec: "mp4a.40.2",
        width: 1080,
        height: 1920,
        hasVideo: true,
        hasAudio: true,
        totalBitrate: 3000,
        filesize: 10 * MB,
      },
    ];
    const pick = recommendSmart(portrait, rule({ maxHeight: 720, maxFilesizeMB: 100 }));
    expect(pick?.formatId).toBe("v576");
    expect(pick?.height).toBe(576);
  });
});

describe("estimateForQuality", () => {
  it("estimates a resolution cap and adds best audio", () => {
    const estimate = estimateForQuality(formats, 1080);
    expect(estimate.count).toBe(2);
    expect(estimate.label).toContain("1080p");
    expect(estimate.size).toBe(95 * MB);
    expect(estimateForQuality(formats, "best").count).toBe(3);
    expect(estimateForQuality([], "best").count).toBe(0);

    const fallback = estimateForQuality(formats, 360);
    expect(fallback.count).toBe(3);
    expect(fallback.label).toContain("Above 360p cap");
    expect(fallback.size).toBe(50 * MB);
  });
});
