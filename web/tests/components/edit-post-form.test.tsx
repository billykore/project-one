import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ComposerState } from "@/components/posts/image-composer";

const push = vi.fn();
const refresh = vi.fn();
vi.mock("next/navigation", () => ({ useRouter: () => ({ push, refresh }) }));
vi.mock("next/link", () => ({
  default: ({ children, ...props }: { children: React.ReactNode; [key: string]: unknown }) => React.createElement("a", props, children),
}));

// The composer is exercised in its own tests; here it reports a fixed list.
let composerState: ComposerState = { entries: [], blocking: false };
vi.mock("@/components/posts/image-composer", () => ({
  ImageComposer: ({ onChange }: { onChange: (s: ComposerState) => void }) => {
    React.useEffect(() => onChange(composerState), [onChange]);
    return null;
  },
}));

const discardPostImage = vi.fn();
vi.mock("@/lib/post-images-api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/post-images-api")>()),
  discardPostImage: (...args: unknown[]) => discardPostImage(...args),
}));

const { EditPostForm, editPayload } = await import("@/components/posts/edit-post-form");

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  push.mockReset();
  refresh.mockReset();
  discardPostImage.mockReset().mockResolvedValue(undefined);
  vi.stubGlobal("fetch", vi.fn());
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});
afterEach(() => {
  act(() => root.unmount());
  vi.unstubAllGlobals();
});

const post = { id: 5, title: "Harbour", content: "Boats", images: [] };

async function renderForm() {
  await act(async () => root.render(<EditPostForm post={post} />));
}

async function submit() {
  await act(async () => {
    container.querySelector("form")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
  });
}

describe("editPayload", () => {
  it("sends the complete ordered list with id or upload_id per entry", () => {
    expect(
      editPayload("T", "C", [
        { upload_id: "u-1", alt_text: "new" },
        { id: "i-2", alt_text: "" },
      ]),
    ).toEqual({ title: "T", content: "C", images: [{ upload_id: "u-1", alt_text: "new" }, { id: "i-2" }] });
    expect(editPayload("T", "C", []).images).toEqual([]);
  });
});

describe("EditPostForm", () => {
  it("PUTs the edit in the composer's order and returns to the post", async () => {
    composerState = { entries: [{ upload_id: "u-1", alt_text: "" }, { id: "i-2", alt_text: "kept" }], blocking: false };
    vi.mocked(global.fetch).mockResolvedValue(new Response(JSON.stringify({ id: 5 }), { status: 200, headers: { "Content-Type": "application/json" } }));
    await renderForm();
    await submit();

    const [url, init] = vi.mocked(global.fetch).mock.calls[0];
    expect(url).toBe("/api/posts/5");
    expect((init as RequestInit).method).toBe("PUT");
    expect(JSON.parse(String((init as RequestInit).body))).toEqual({
      title: "Harbour",
      content: "Boats",
      images: [{ upload_id: "u-1" }, { id: "i-2", alt_text: "kept" }],
    });
    expect(push).toHaveBeenCalledWith("/posts/5");
  });

  it("keeps everything and shows the reason when the save is refused", async () => {
    composerState = { entries: [{ id: "i-2", alt_text: "" }], blocking: false };
    vi.mocked(global.fetch).mockResolvedValue(
      new Response(JSON.stringify({ type: "http://localhost:8080/errors/permission-denied", title: "Forbidden", status: 403, detail: "You can only change your own posts.", instance: "/posts/5" }), {
        status: 403,
        headers: { "Content-Type": "application/problem+json" },
      }),
    );
    await renderForm();
    await submit();

    expect(container.querySelector('[role="alert"]')!.textContent).toBe("You can only change your own posts.");
    expect(container.querySelector<HTMLInputElement>("#title")!.value).toBe("Harbour");
    expect(push).not.toHaveBeenCalled();
  });

  it("does not submit while the composer is blocking", async () => {
    composerState = { entries: [], blocking: true };
    await renderForm();
    expect(container.querySelector<HTMLButtonElement>('button[type="submit"]')!.disabled).toBe(true);
    await submit();
    expect(global.fetch).not.toHaveBeenCalled();
  });

  it("discards uploads made during an abandoned edit", async () => {
    composerState = { entries: [{ upload_id: "u-1", alt_text: "" }, { id: "i-2", alt_text: "" }], blocking: false };
    await renderForm();
    act(() => {
      Array.from(container.querySelectorAll("a")).find((a) => a.textContent === "Cancel")!.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    });
    expect(discardPostImage).toHaveBeenCalledTimes(1);
    expect(discardPostImage).toHaveBeenCalledWith("u-1");
  });
});
