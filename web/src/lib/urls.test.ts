import { describe, expect, it } from "vitest";
import { extractUrls, firstClipboardLink, looksLikeUrl } from "@/lib/urls";

describe("extractUrls", () => {
  it("extracts several links from free-form text", () => {
    const text =
      "Watch https://youtu.be/dQw4w9WgXcQ, then https://www.youtube.com/playlist?list=PL1234567890. Also (https://youtube.com/shorts/dQw4w9WgXcQ).";
    expect(extractUrls(text)).toEqual([
      "https://youtu.be/dQw4w9WgXcQ",
      "https://www.youtube.com/playlist?list=PL1234567890",
      "https://youtube.com/shorts/dQw4w9WgXcQ",
    ]);
  });

  it("normalizes bare YouTube and www links", () => {
    expect(extractUrls("youtube.com/watch?v=dQw4w9WgXcQ www.youtube.com/watch?v=dQw4w9WgXcQ")).toEqual([
      "https://youtube.com/watch?v=dQw4w9WgXcQ",
      "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
    ]);
  });

  it("deduplicates exact links and ignores ordinary prose", () => {
    const link = "https://www.youtube.com/watch?v=dQw4w9WgXcQ";
    expect(extractUrls(`${link} ${link}`)).toEqual([link]);
    expect(extractUrls("there is no link here")).toEqual([]);
    expect(extractUrls("")).toEqual([]);
    expect(extractUrls("https://example.com/video.mp4")).toEqual(["https://example.com/video.mp4"]);
  });
});

describe("link helpers", () => {
  it("detects and returns the first link", () => {
    expect(looksLikeUrl("nothing here")).toBe(false);
    expect(looksLikeUrl("go to youtu.be/dQw4w9WgXcQ")).toBe(true);
    expect(firstClipboardLink("first https://youtu.be/aaaaaaaaaaa second https://youtu.be/bbbbbbbbbbb")).toBe(
      "https://youtu.be/aaaaaaaaaaa",
    );
    expect(firstClipboardLink("no links")).toBeNull();
  });
});
