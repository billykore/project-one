import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { PostImage } from "@/lib/types/post.types";

// Render next/image as a plain <img>, passing through the loader-built src.
vi.mock("next/image", () => ({
  default: (props: React.ImgHTMLAttributes<HTMLImageElement> & { loader?: (p: { src: string; width: number }) => string }) => {
    const rest: Record<string, unknown> = { ...props };
    const loader = props.loader;
    delete rest.loader;
    return React.createElement("img", { ...rest, src: loader ? loader({ src: String(props.src), width: 640 }) : props.src });
  },
}));

const { PostImageGallery } = await import("@/components/posts/post-image-gallery");

const image = (id: string, position: number, alt?: string): PostImage => ({
  id,
  position,
  width: 300 + position,
  height: 200,
  alt_text: alt,
  urls: { thumb: `/media/images/${id}/thumb`, display: `/media/images/${id}/display`, full: `/media/images/${id}/full` },
});

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});
afterEach(() => act(() => root.unmount()));

const render = (node: React.ReactNode) => act(() => root.render(node));
const imgs = () => Array.from(container.querySelectorAll("img"));

describe("PostImageGallery", () => {
  it("renders nothing without images", () => {
    render(<PostImageGallery images={undefined} />);
    expect(container.innerHTML).toBe("");
    render(<PostImageGallery images={[]} />);
    expect(container.innerHTML).toBe("");
  });

  it("keeps the author's order and reserves each image's natural size", () => {
    render(<PostImageGallery images={[image("a", 1, "Boats"), image("b", 2), image("c", 3)]} />);
    expect(imgs().map((img) => img.getAttribute("src"))).toEqual([
      "/api/media/images/a/thumb",
      "/api/media/images/b/thumb",
      "/api/media/images/c/thumb",
    ]);
    expect(imgs().map((img) => [img.getAttribute("width"), img.getAttribute("height")])).toEqual([
      ["301", "200"],
      ["302", "200"],
      ["303", "200"],
    ]);
    expect(imgs().every((img) => img.getAttribute("loading") === "lazy")).toBe(true);
  });

  it("uses alt text, or the image's position when there is none", () => {
    render(<PostImageGallery images={[image("a", 1, "Boats at dusk"), image("b", 2)]} />);
    expect(imgs().map((img) => img.getAttribute("alt"))).toEqual(["Boats at dusk", "Image 2 of 2"]);
    expect(container.querySelector('button[aria-label="Open image 2 of 2 full size"]')).not.toBeNull();
  });

  it("loads only the first image eagerly when asked", () => {
    render(<PostImageGallery images={[image("a", 1), image("b", 2)]} eager />);
    expect(imgs().map((img) => img.getAttribute("loading"))).toEqual(["eager", "lazy"]);
  });

  it("falls back to the alt text when an image cannot load", () => {
    render(<PostImageGallery images={[image("a", 1, "Boats at dusk"), image("b", 2)]} />);
    act(() => {
      imgs()[0].dispatchEvent(new Event("error"));
      imgs()[1].dispatchEvent(new Event("error"));
    });
    const fallbacks = Array.from(container.querySelectorAll('[role="img"]'));
    expect(fallbacks.map((el) => el.textContent)).toEqual(["Boats at dusk", "Image unavailable"]);
    expect(fallbacks[1].getAttribute("aria-label")).toBe("Image 2 of 2");
  });

  it("renders no buttons when not interactive (inside a card link)", () => {
    render(<PostImageGallery images={[image("a", 1)]} interactive={false} />);
    expect(container.querySelector("button")).toBeNull();
    expect(imgs()).toHaveLength(1);
  });
});

describe("ImageLightbox", () => {
  it("opens the full size, navigates with arrow keys, closes with Escape, and returns focus", () => {
    render(<PostImageGallery images={[image("a", 1, "Boats"), image("b", 2)]} />);
    const trigger = container.querySelector<HTMLButtonElement>('button[aria-label="Open image 1 of 2 full size"]')!;
    trigger.focus();
    act(() => trigger.click());

    const dialog = () => document.body.querySelector('[role="dialog"]');
    expect(dialog()).not.toBeNull();
    expect(dialog()!.textContent).toContain("Image 1 of 2");
    expect(dialog()!.textContent).toContain("Boats");

    act(() => window.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight" })));
    expect(dialog()!.textContent).toContain("Image 2 of 2");
    act(() => window.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft" })));
    expect(dialog()!.textContent).toContain("Image 1 of 2");

    act(() => window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })));
    expect(dialog()).toBeNull();
    expect(document.activeElement).toBe(trigger);
  });
});
