import { ApiError, handleApiResponse } from "./errors";
import type { PostImageUpload } from "./types/post.types";

/** Shown whenever image attachments are switched off, whichever route refused. */
export const IMAGES_UNAVAILABLE_MESSAGE = "Image attachments are not available right now.";

/** Shown when the session expires mid-upload; the form keeps everything typed. */
export const SESSION_EXPIRED_MESSAGE = "Your session expired. Sign in again in another tab, then retry.";

// Image requests run while the author is typing. Unlike handleApiResponse,
// a 401 must not navigate away: that would discard the title, body, and alt
// text (spec edge case: session expires mid-upload).
function sessionExpired(path: string): ApiError {
  return new ApiError({ type: "about:blank#session-expired", title: "Unauthorized", status: 401, detail: SESSION_EXPIRED_MESSAGE, instance: path });
}

const SLUG_MESSAGES: Record<string, string> = {
  "image-missing": "Choose an image file to upload.",
  "image-too-large": "Images must be 5 MB or smaller.",
  "image-unsupported-format": "Only JPEG, PNG, and WebP images are accepted.",
  "image-animated": "Animated images are not supported.",
  "image-too-many-pixels": "Images must be 50 megapixels or smaller.",
  "image-unreadable": "The image file is damaged or could not be read.",
  "image-pending-limit": "You have too many unsaved image uploads. Save or remove some before uploading more.",
  "image-limit-exceeded": "A post can have at most 4 images.",
  "image-alt-text-too-long": "Alt text must be 300 characters or fewer.",
  "image-upload-unavailable": "One or more images are no longer available. Upload them again.",
  "post-content-required": "A post needs text or at least one image.",
  "post-images-unavailable": IMAGES_UNAVAILABLE_MESSAGE,
  "media-storage-unavailable": "Images are temporarily unavailable. Try again shortly.",
  "image-processing-busy": "Image processing is busy. Try again shortly.",
  "session-expired": SESSION_EXPIRED_MESSAGE,
};

/** The last path or fragment segment of a problem type URI, e.g. "image-too-large". */
export function problemSlug(type: string | undefined): string {
  if (!type) return "";
  const parts = type.split(/[/#]/);
  return parts[parts.length - 1] ?? "";
}

/**
 * Turns an API error from the image routes into a user-facing message. A
 * disabled feature reads the same to the author whichever route refused:
 * uploadPostImage turns the upload gate's 404 into post-images-unavailable,
 * which create and update return directly (403).
 */
export function problemMessage(error: unknown): string {
  if (!(error instanceof ApiError)) {
    return error instanceof Error && error.message ? error.message : "Something went wrong. Try again.";
  }
  const slug = problemSlug(error.type);
  if (slug === "post-images-unavailable") {
    return IMAGES_UNAVAILABLE_MESSAGE;
  }
  return SLUG_MESSAGES[slug] ?? (error.message || "Something went wrong. Try again.");
}

export async function uploadPostImage(file: File, signal?: AbortSignal): Promise<PostImageUpload> {
  const body = new FormData();
  body.append("file", file);
  const response = await fetch("/api/posts/images", { method: "POST", body, signal });
  if (response.status === 401) throw sessionExpired("/api/posts/images");
  try {
    return await handleApiResponse<PostImageUpload>(response);
  } catch (error) {
    // The upload route exists whenever the feature is on, so its feature gate
    // is the only source of a 404 here.
    if (error instanceof ApiError && error.status === 404) {
      throw new ApiError({ type: "about:blank#post-images-unavailable", title: "Not Found", status: 404, detail: IMAGES_UNAVAILABLE_MESSAGE, instance: "/api/posts/images" });
    }
    throw error;
  }
}

export async function discardPostImage(uploadId: string): Promise<void> {
  const path = `/api/posts/images/${encodeURIComponent(uploadId)}`;
  const response = await fetch(path, { method: "DELETE" });
  if (response.status === 401) throw sessionExpired(path);
  await handleApiResponse<unknown>(response);
}
