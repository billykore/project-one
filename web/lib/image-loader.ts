import type { ImageLoaderProps } from "next/image";

/**
 * Picks the smallest stored variant that covers the requested width. Images
 * are served by the Go API through /api/media; the built-in optimizer is
 * bypassed because its cache would keep removed images reachable for hours.
 *
 * `src` is an API-relative variant URL such as /media/images/<id>/full.
 */
export function postImageLoader({ src, width }: ImageLoaderProps): string {
  const variant = width <= 640 ? "thumb" : width <= 1280 ? "display" : "full";
  const base = src.replace(/\/(thumb|display|full)$/, "");
  return `/api${base}/${variant}`;
}
