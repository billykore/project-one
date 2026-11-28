import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "@/lib/errors";
import { IMAGES_UNAVAILABLE_MESSAGE, SESSION_EXPIRED_MESSAGE, discardPostImage, problemMessage, problemSlug, uploadPostImage } from "@/lib/post-images-api";

const problem = (status: number, type: string, detail: string) =>
  new ApiError({ type, title: "t", status, detail, instance: "/api/posts" });

describe("problemMessage", () => {
  it("shows one message for the attach path's feature-off response", () => {
    const attachPath = problem(403, "http://localhost:8080/errors/post-images-unavailable", "Image attachments are not available.");
    expect(problemMessage(attachPath)).toBe(IMAGES_UNAVAILABLE_MESSAGE);
    expect(IMAGES_UNAVAILABLE_MESSAGE).toBe("Image attachments are not available right now.");
  });

  it("maps image problem types by slug and falls back to the detail", () => {
    expect(problemMessage(problem(413, "http://localhost:8080/errors/image-too-large", "x"))).toBe("Images must be 5 MB or smaller.");
    expect(problemMessage(problem(422, "about:blank#image-animated", "x"))).toBe("Animated images are not supported.");
    expect(problemMessage(problem(500, "about:blank", "Something specific"))).toBe("Something specific");
  });

  it("extracts slugs from URI and fragment forms", () => {
    expect(problemSlug("https://example.test/errors/image-unreadable")).toBe("image-unreadable");
    expect(problemSlug("about:blank#image-missing")).toBe("image-missing");
    expect(problemSlug(undefined)).toBe("");
  });
});

describe("uploadPostImage", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("reports the upload gate's 404 with the same message as the attach path", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ type: "http://localhost:8080/errors/not-found", title: "Not Found", status: 404, detail: "Resource not found", instance: "/posts/images" }), {
          status: 404,
          headers: { "Content-Type": "application/problem+json" },
        }),
      ),
    );
    const error = await uploadPostImage(new File(["x"], "a.jpg")).catch((e: unknown) => e);
    expect(problemMessage(error)).toBe(IMAGES_UNAVAILABLE_MESSAGE);
  });
});

describe("expired sessions", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("rejects with a retryable message instead of navigating to the login page", async () => {
    const assign = vi.spyOn(window, "location", "get");
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(JSON.stringify({ status: 401 }), { status: 401, headers: { "Content-Type": "application/problem+json" } })));
    const uploadError = await uploadPostImage(new File(["x"], "a.jpg")).catch((e: unknown) => e);
    const discardError = await discardPostImage("0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11").catch((e: unknown) => e);
    expect(problemMessage(uploadError)).toBe(SESSION_EXPIRED_MESSAGE);
    expect(problemMessage(discardError)).toBe(SESSION_EXPIRED_MESSAGE);
    expect(assign).not.toHaveBeenCalled();
  });
});
