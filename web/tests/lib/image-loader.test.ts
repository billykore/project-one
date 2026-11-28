import { describe, expect, it } from "vitest";
import { postImageLoader } from "@/lib/image-loader";

const src = "/media/images/0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11/full";

describe("postImageLoader", () => {
  it.each([
    [320, "thumb"],
    [640, "thumb"],
    [641, "display"],
    [1280, "display"],
    [1281, "full"],
    [3840, "full"],
  ])("width %i uses the %s variant through the BFF", (width, variant) => {
    expect(postImageLoader({ src, width })).toBe(`/api/media/images/0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11/${variant}`);
  });
});
