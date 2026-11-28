import { describe, expect, it } from "vitest";
import { MAX_IMAGE_BYTES, checkImageFile, countCodePoints, sniffImageFormat } from "@/lib/image-validation";

const JPEG = [0xff, 0xd8, 0xff, 0xe0];
const PNG = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a];
const WEBP = [...new TextEncoder().encode("RIFF"), 0, 0, 0, 0, ...new TextEncoder().encode("WEBPVP8 ")];

function fileOf(head: number[], size: number, name = "photo.jpg", type = "image/jpeg"): File {
  const bytes = new Uint8Array(size);
  bytes.set(head.slice(0, size));
  return new File([bytes], name, { type });
}

describe("checkImageFile", () => {
  it.each([
    ["jpeg", JPEG],
    ["png", PNG],
    ["webp", WEBP],
  ])("accepts %s by its magic bytes", async (format, head) => {
    await expect(checkImageFile(fileOf(head, 64))).resolves.toEqual({ ok: true, format });
  });

  it("ignores the name and declared type: text named .jpg is rejected", async () => {
    const file = new File(["just some text, not an image"], "holiday.jpg", { type: "image/jpeg" });
    await expect(checkImageFile(file)).resolves.toEqual({ ok: false, reason: "unsupported_format" });
  });

  it("accepts exactly 5 MB and rejects one byte more", async () => {
    await expect(checkImageFile(fileOf(JPEG, MAX_IMAGE_BYTES))).resolves.toEqual({ ok: true, format: "jpeg" });
    await expect(checkImageFile(fileOf(JPEG, MAX_IMAGE_BYTES + 1))).resolves.toEqual({ ok: false, reason: "too_large" });
  });

  it("rejects empty files", async () => {
    await expect(checkImageFile(new File([], "empty.png"))).resolves.toEqual({ ok: false, reason: "empty" });
  });

  it("rejects GIF", () => {
    expect(sniffImageFormat(new TextEncoder().encode("GIF89a......"))).toBeNull();
  });
});

describe("countCodePoints", () => {
  it("counts code points, not UTF-16 units", () => {
    expect(countCodePoints("é".repeat(300))).toBe(300);
    expect(countCodePoints("😀😀")).toBe(2);
    expect("😀😀".length).toBe(4);
  });
});
