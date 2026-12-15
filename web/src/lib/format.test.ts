import { afterEach, describe, expect, it, vi } from "vitest";
import {
  basename,
  formatBytes,
  formatDays,
  formatDuration,
  formatEta,
  formatLongDuration,
  formatSpeed,
  platformName,
  timeAgo,
  timeUntil,
} from "@/lib/format";

afterEach(() => {
  vi.useRealTimers();
});

describe("formatBytes", () => {
  it("formats bytes across units", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(-4)).toBe("0 B");
    expect(formatBytes(null)).toBe("0 B");
    expect(formatBytes(1023)).toBe("1023 B");
    expect(formatBytes(1024)).toBe("1.0 KB");
    expect(formatBytes(1536)).toBe("1.5 KB");
    expect(formatBytes(10 * 1024 * 1024)).toBe("10.0 MB");
    expect(formatBytes(120 * 1024 * 1024)).toBe("120 MB");
  });

  it("formats throughput per second", () => {
    expect(formatSpeed(0)).toBe("0 B/s");
    expect(formatSpeed(1536)).toBe("1.5 KB/s");
    expect(formatSpeed(5 * 1024 * 1024)).toBe("5.0 MB/s");
  });
});

describe("durations", () => {
  it("formats clock and prose durations", () => {
    expect(formatDuration(0)).toBe("0:00");
    expect(formatDuration(59)).toBe("0:59");
    expect(formatDuration(60)).toBe("1:00");
    expect(formatDuration(3661)).toBe("1:01:01");
    expect(formatLongDuration(0)).toBe("Unknown");
    expect(formatLongDuration(90)).toBe("1m 30s");
    expect(formatLongDuration(3660)).toBe("1h 1m");
    expect(formatEta(0)).toBe("n/a");
    expect(formatEta(45)).toBe("45s");
    expect(formatEta(90)).toBe("1m 30s");
    expect(formatEta(3660)).toBe("1h 1m");
  });
});

describe("relative times", () => {
  it("describes recent times", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-15T12:00:00Z"));
    const now = Date.now();
    const ago = (seconds: number) => new Date(now - seconds * 1000).toISOString();
    expect(timeAgo(ago(10))).toBe("Just now");
    expect(timeAgo(ago(600))).toBe("10m ago");
    expect(timeAgo(ago(7200))).toBe("2h ago");
    expect(timeAgo(ago(3 * 86400))).toBe("3d ago");
    expect(timeAgo(null)).toBe("Never");
    expect(timeUntil(new Date(now + 45_000).toISOString())).toBe("in 45s");
    expect(timeUntil(new Date(now + 300_000).toISOString())).toBe("in 5m");
    expect(timeUntil(new Date(now + 7200_000).toISOString())).toBe("in 2h");
    expect(timeUntil(undefined)).toBe("Not scheduled");
  });
});

describe("small helpers", () => {
  it("formats day sets and path fragments", () => {
    expect(formatDays([])).toBe("No days");
    expect(formatDays([0, 1, 2, 3, 4, 5, 6])).toBe("Every day");
    expect(formatDays([1, 3, 5])).toBe("Mon, Wed, Fri");
    expect(basename("/home/user/Videos/clip.mp4")).toBe("clip.mp4");
    expect(platformName("https://www.youtube.com/watch?v=abc")).toBe("YouTube");
    expect(platformName("https://www.tiktok.com/@creator/video/7195741644585454894")).toBe("TikTok");
    expect(platformName("https://www.instagram.com/p/CmCVWoIr9OH/")).toBe("Instagram");
    expect(platformName("https://media.example.com/clip")).toBe("media.example.com");
    expect(platformName("not a url")).toBe("Media");
  });
});
