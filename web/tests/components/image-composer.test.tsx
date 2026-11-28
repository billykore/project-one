import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ComposerState } from "@/components/posts/image-composer";

const flag = { enabled: true };
vi.mock("@/hooks/use-feature-flag", () => ({
  useFeatureFlag: () => ({ enabled: flag.enabled, loading: false, error: null, decision: null }),
}));

const uploadPostImage = vi.fn();
const discardPostImage = vi.fn();
vi.mock("@/lib/post-images-api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/post-images-api")>()),
  uploadPostImage: (...args: unknown[]) => uploadPostImage(...args),
  discardPostImage: (...args: unknown[]) => discardPostImage(...args),
}));

vi.mock("next/image", () => ({
  default: (props: React.ImgHTMLAttributes<HTMLImageElement> & { fill?: boolean; unoptimized?: boolean }) => {
    const rest = { ...props };
    delete rest.fill;
    delete rest.unoptimized;
    return React.createElement("img", rest);
  },
}));

const { ImageComposer } = await import("@/components/posts/image-composer");

const JPEG = new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 0, 0, 0, 0, 0, 0, 0, 0]);
const jpeg = (name: string) => new File([JPEG], name, { type: "image/jpeg" });

let container: HTMLDivElement;
let root: Root;
let latest: ComposerState;

async function flush() {
  await act(async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve();
  });
}

async function render(props: Partial<React.ComponentProps<typeof ImageComposer>> = {}) {
  await act(async () => {
    root.render(<ImageComposer onChange={(state) => (latest = state)} {...props} />);
  });
  await flush();
}

async function selectFiles(files: File[]) {
  const input = container.querySelector<HTMLInputElement>('input[type="file"]')!;
  Object.defineProperty(input, "files", { value: files, configurable: true });
  await act(async () => {
    input.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await flush();
}

function typeInto(element: HTMLTextAreaElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!;
  act(() => {
    setter.call(element, value);
    element.dispatchEvent(new Event("input", { bubbles: true }));
  });
}

const click = (label: string) =>
  act(() => {
    container.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)!.click();
  });

const itemLabels = () => Array.from(container.querySelectorAll("li[aria-label]")).map((li) => li.querySelector("img")!.getAttribute("src"));

beforeEach(() => {
  flag.enabled = true;
  uploadPostImage.mockReset();
  discardPostImage.mockReset();
  let n = 0;
  uploadPostImage.mockImplementation(async (file: File) => ({ upload_id: `00000000-0000-4000-8000-00000000000${++n}`, width: 1, height: 1, content_type: "image/jpeg", expires_at: "", name: file.name }));
  discardPostImage.mockResolvedValue(undefined);
  let url = 0;
  URL.createObjectURL = vi.fn(() => `blob:preview-${++url}`);
  URL.revokeObjectURL = vi.fn();
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
});

describe("ImageComposer", () => {
  it("uploads selected images immediately and reports them in order", async () => {
    await render();
    await selectFiles([jpeg("a.jpg"), jpeg("b.jpg"), jpeg("c.jpg")]);

    expect(uploadPostImage).toHaveBeenCalledTimes(3);
    expect(latest.blocking).toBe(false);
    expect(latest.entries.map((e) => e.upload_id)).toEqual([
      "00000000-0000-4000-8000-000000000001",
      "00000000-0000-4000-8000-000000000002",
      "00000000-0000-4000-8000-000000000003",
    ]);
  });

  it("refuses a fifth image with a clear message", async () => {
    await render();
    await selectFiles([jpeg("1.jpg"), jpeg("2.jpg"), jpeg("3.jpg"), jpeg("4.jpg"), jpeg("5.jpg")]);

    expect(latest.entries).toHaveLength(4);
    expect(container.querySelector('[role="alert"]')!.textContent).toContain("A post can have at most 4 images");
  });

  it("rejects a renamed text file but keeps the other images", async () => {
    await render();
    await selectFiles([jpeg("good.jpg"), new File(["not an image"], "fake.jpg", { type: "image/jpeg" })]);

    expect(latest.entries).toHaveLength(1);
    expect(container.querySelector('[role="alert"]')!.textContent).toContain(`"fake.jpg" isn't a JPEG, PNG, or WebP image`);
  });

  it("marks a failed upload as blocking and offers a retry", async () => {
    uploadPostImage.mockRejectedValueOnce(new Error("Network down"));
    await render();
    await selectFiles([jpeg("a.jpg")]);

    expect(latest.blocking).toBe(true);
    expect(container.textContent).toContain("Network down");
    await act(async () => click("Retry uploading image 1"));
    await flush();
    expect(latest.blocking).toBe(false);
    expect(latest.entries).toHaveLength(1);
  });

  it("keeps everything when the session expires mid-upload and offers a retry", async () => {
    const { ApiError } = await import("@/lib/errors");
    const { SESSION_EXPIRED_MESSAGE } = await import("@/lib/post-images-api");
    uploadPostImage.mockRejectedValueOnce(new ApiError({ type: "about:blank#session-expired", title: "Unauthorized", status: 401, detail: SESSION_EXPIRED_MESSAGE, instance: "/api/posts/images" }));
    await render();
    await selectFiles([jpeg("a.jpg")]);
    const alt = container.querySelector<HTMLTextAreaElement>("textarea")!;
    typeInto(alt, "Boats at dusk");

    expect(container.textContent).toContain(SESSION_EXPIRED_MESSAGE);
    expect(latest.blocking).toBe(true);
    expect(alt.value).toBe("Boats at dusk");
    await act(async () => click("Retry uploading image 1"));
    await flush();
    expect(latest.blocking).toBe(false);
    expect(latest.entries[0].alt_text).toBe("Boats at dusk");
  });

  it("reorders with keyboard-operable buttons and announces the move", async () => {
    await render();
    await selectFiles([jpeg("a.jpg"), jpeg("b.jpg")]);
    const before = latest.entries.map((e) => e.upload_id);

    const later = container.querySelector<HTMLButtonElement>('button[aria-label="Move image 1 later"]')!;
    later.focus();
    expect(document.activeElement).toBe(later);
    click("Move image 1 later");

    expect(latest.entries.map((e) => e.upload_id)).toEqual([before[1], before[0]]);
    expect(container.querySelector('[aria-live="polite"]')!.textContent).toBe("Image moved to position 2 of 2.");
    expect(container.querySelector<HTMLButtonElement>('button[aria-label="Move image 1 earlier"]')!.disabled).toBe(true);
  });

  it("allows 300 alt-text characters and blocks at 301 without truncating", async () => {
    await render();
    await selectFiles([jpeg("a.jpg")]);
    const alt = container.querySelector<HTMLTextAreaElement>("textarea")!;

    typeInto(alt, "é".repeat(300));
    expect(latest.blocking).toBe(false);
    expect(alt.getAttribute("aria-invalid")).toBe("false");
    expect(container.textContent).toContain("300/300");

    typeInto(alt, "é".repeat(301));
    expect(alt.value).toHaveLength(301);
    expect(alt.getAttribute("aria-invalid")).toBe("true");
    expect(latest.blocking).toBe(true);
    const errorId = alt.getAttribute("aria-describedby")!.split(" ")[1];
    expect(document.getElementById(errorId)!.textContent).toBe("Alt text for image 1 must be 300 characters or fewer.");
  });

  it("discards a removed upload and revokes its preview", async () => {
    await render();
    await selectFiles([jpeg("a.jpg")]);
    click("Remove image 1");

    expect(latest.entries).toHaveLength(0);
    expect(discardPostImage).toHaveBeenCalledWith("00000000-0000-4000-8000-000000000001");
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:preview-1");
  });

  it("is hidden when the flag is off and there are no images", async () => {
    flag.enabled = false;
    await render();
    expect(container.innerHTML).toBe("");
  });

  it("keeps existing images removable and reorderable but hides Add when the flag is off", async () => {
    flag.enabled = false;
    const image = (id: string) => ({ id, position: 1, width: 1, height: 1, urls: { thumb: `/media/images/${id}/thumb`, display: "", full: "" } });
    await render({ existingImages: [image("a"), image("b")] });

    expect(container.querySelector('input[type="file"]')).toBeNull();
    expect(itemLabels()).toEqual(["/api/media/images/a/thumb", "/api/media/images/b/thumb"]);
    click("Move image 2 earlier");
    expect(latest.entries.map((e) => e.id)).toEqual(["b", "a"]);
    click("Remove image 1");
    expect(latest.entries.map((e) => e.id)).toEqual(["a"]);
    expect(discardPostImage).not.toHaveBeenCalled();
  });
});
