import { describe, expect, it } from "vitest";
import { defaultImageConfig, imageProjectDocument } from "./studio";
import type { LibraryFile } from "@/types";

function image(id: string): LibraryFile {
  return {
    id,
    kind: "image",
    path: `/media/${id}.png`,
    root: "/media",
    title: id,
    platform: "Local",
    duration: 0,
    size: 1,
    subtitleFiles: [],
    tags: [],
    favorite: false,
    missing: false,
    watched: false,
    watchPosition: 0,
    downloadedAt: "",
    createdAt: "",
    updatedAt: "",
  };
}

describe("imageProjectDocument", () => {
  it("retains the full ordered selection for batch and collage projects", () => {
    const document = imageProjectDocument("batch", [image("first"), image("second"), image("third")], defaultImageConfig());
    expect(document.sourceFileId).toBe("first");
    expect(document.sourceFileIds).toEqual(["first", "second", "third"]);
    expect(document.mode).toBe("batch");
  });
});
