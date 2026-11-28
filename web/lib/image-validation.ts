// Client-side pre-checks for post images. They give instant feedback only;
// the backend sniffs and decodes every upload and is always authoritative.

export const MAX_IMAGE_BYTES = 5 * 1024 * 1024;
export const MAX_IMAGES_PER_POST = 4;
export const MAX_ALT_TEXT = 300;
export const ACCEPTED_IMAGE_TYPES = "image/jpeg,image/png,image/webp";

export type ImageFormat = "jpeg" | "png" | "webp";
export type ImageCheckFailure = "empty" | "too_large" | "unsupported_format";
export type ImageCheckResult = { ok: true; format: ImageFormat } | { ok: false; reason: ImageCheckFailure };

const PNG_SIGNATURE = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a];

/** Detects the real format from the first bytes, ignoring the name and declared type. */
export function sniffImageFormat(bytes: Uint8Array): ImageFormat | null {
  if (bytes.length >= 3 && bytes[0] === 0xff && bytes[1] === 0xd8 && bytes[2] === 0xff) return "jpeg";
  if (bytes.length >= 8 && PNG_SIGNATURE.every((b, i) => bytes[i] === b)) return "png";
  const ascii = (from: number, to: number) => String.fromCharCode(...bytes.slice(from, to));
  if (bytes.length >= 12 && ascii(0, 4) === "RIFF" && ascii(8, 12) === "WEBP") return "webp";
  return null;
}

async function readHead(file: Blob, length: number): Promise<Uint8Array> {
  const slice = file.slice(0, length);
  if (typeof slice.arrayBuffer === "function") return new Uint8Array(await slice.arrayBuffer());
  return new Uint8Array(
    await new Promise<ArrayBuffer>((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(reader.result as ArrayBuffer);
      reader.onerror = () => reject(reader.error);
      reader.readAsArrayBuffer(slice);
    }),
  );
}

export async function checkImageFile(file: Blob): Promise<ImageCheckResult> {
  if (file.size === 0) return { ok: false, reason: "empty" };
  if (file.size > MAX_IMAGE_BYTES) return { ok: false, reason: "too_large" };
  const format = sniffImageFormat(await readHead(file, 12));
  return format ? { ok: true, format } : { ok: false, reason: "unsupported_format" };
}

export function imageCheckMessage(reason: ImageCheckFailure, fileName: string): string {
  switch (reason) {
    case "too_large":
      return `"${fileName}" is larger than 5 MB. Images must be 5 MB or smaller.`;
    case "unsupported_format":
      return `"${fileName}" isn't a JPEG, PNG, or WebP image. Only those formats are accepted.`;
    default:
      return `"${fileName}" is empty. Choose an image file.`;
  }
}

/** Counts Unicode code points, matching the server's 300-character alt-text rule. */
export function countCodePoints(text: string): number {
  return [...text].length;
}
