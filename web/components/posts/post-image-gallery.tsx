"use client";

import React, { useState } from "react";
import Image from "next/image";
import { ImageLightbox } from "@/components/posts/image-lightbox";
import { postImageLoader } from "@/lib/image-loader";
import type { PostImage } from "@/lib/types/post.types";

interface PostImageGalleryProps {
  images?: PostImage[];
  /** Load the first image eagerly (above-the-fold detail view). Others always lazy-load. */
  eager?: boolean;
  /**
   * False renders images without buttons or a viewer, for use inside a link
   * (a post card), where nested interactive elements are invalid.
   */
  interactive?: boolean;
  className?: string;
}

/**
 * A post's images in the author's order. Each image keeps its natural aspect
 * ratio: the API's width and height reserve space before it loads, so the
 * page does not shift. A failed image falls back to its alt text.
 */
export function PostImageGallery({ images, eager = false, interactive = true, className = "" }: PostImageGalleryProps) {
  const [openIndex, setOpenIndex] = useState<number | null>(null);
  const [failed, setFailed] = useState<Record<string, boolean>>({});
  if (!images || images.length === 0) return null;

  const count = images.length;
  const sizes = count === 1 ? "(max-width: 768px) 100vw, 672px" : "(max-width: 768px) 50vw, 336px";

  return (
    <div className={`grid items-start gap-2 ${count === 1 ? "grid-cols-1" : "grid-cols-2"} ${className}`.trim()}>
      {images.map((image, i) => {
        const label = `Image ${i + 1} of ${count}`;
        const alt = image.alt_text || label;
        if (failed[image.id]) {
          return (
            <div
              key={image.id}
              role="img"
              aria-label={alt}
              className="grid place-items-center border border-rule bg-sunken p-3 text-center"
              style={{ aspectRatio: `${image.width} / ${image.height}` }}
            >
              <span className="meta normal-case">{image.alt_text || "Image unavailable"}</span>
            </div>
          );
        }
        const picture = (
          <Image
              loader={postImageLoader}
              src={image.urls.full}
              alt={alt}
              width={image.width}
              height={image.height}
              sizes={sizes}
              loading={eager && i === 0 ? "eager" : "lazy"}
              fetchPriority={eager && i === 0 ? "high" : undefined}
              decoding="async"
              className="h-auto w-full"
              onError={() => setFailed((current) => ({ ...current, [image.id]: true }))}
            />
        );
        if (!interactive) {
          return (
            <div key={image.id} className="overflow-hidden border border-rule bg-sunken">
              {picture}
            </div>
          );
        }
        return (
          <button
            key={image.id}
            type="button"
            className="block overflow-hidden border border-rule bg-sunken focus-visible:outline-2 focus-visible:outline-accent"
            onClick={() => setOpenIndex(i)}
            aria-label={`Open image ${i + 1} of ${count} full size`}
          >
            {picture}
          </button>
        );
      })}
      {interactive && <ImageLightbox images={images} index={openIndex} onClose={() => setOpenIndex(null)} onNavigate={setOpenIndex} />}
    </div>
  );
}
