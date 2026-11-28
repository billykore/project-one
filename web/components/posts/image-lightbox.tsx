"use client";

import React, { useEffect } from "react";
import { createPortal } from "react-dom";
import Image from "next/image";
import { Modal } from "@/components/ui/modal";
import { postImageLoader } from "@/lib/image-loader";
import type { PostImage } from "@/lib/types/post.types";

interface ImageLightboxProps {
  images: PostImage[];
  /** Index of the open image, or null when closed. */
  index: number | null;
  onClose: () => void;
  onNavigate: (index: number) => void;
}

/**
 * Full-size viewer built on the shared Modal, which already closes on Escape
 * or backdrop click and returns focus to the thumbnail that opened it.
 */
export function ImageLightbox({ images, index, onClose, onNavigate }: ImageLightboxProps) {
  const open = index !== null && index >= 0 && index < images.length;
  const count = images.length;

  useEffect(() => {
    if (!open || count < 2) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "ArrowLeft") onNavigate((index! - 1 + count) % count);
      if (event.key === "ArrowRight") onNavigate((index! + 1) % count);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, index, count, onNavigate]);

  // Keep the Modal mounted and drive its open prop: the Modal returns focus to
  // the opening thumbnail when it transitions from open to closed.
  const current = open ? index : 0;
  const image = images[current];
  const label = `Image ${current + 1} of ${count}`;

  // Portal to <body> so a parent stacking context (for example a post card
  // raised above its stretched link) cannot trap the fixed overlay.
  if (typeof document === "undefined") return null;
  return createPortal(
    <Modal open={open && image !== undefined} onClose={onClose} rubric="Full size" title={label} labelledBy="image-lightbox-title" className="max-w-5xl!">
      {image && (
        <>
          <figure className="mt-4">
            <Image
              loader={postImageLoader}
              src={image.urls.full}
              alt={image.alt_text || label}
              width={image.width}
              height={image.height}
              sizes="(max-width: 1024px) 100vw, 1024px"
              className="mx-auto h-auto max-h-[70vh] w-auto max-w-full object-contain"
            />
            {image.alt_text && <figcaption className="prose-lead mt-3 text-sm">{image.alt_text}</figcaption>}
          </figure>
          <div className="mt-5 flex flex-wrap items-center justify-between gap-2">
            {count > 1 ? (
              <div className="flex gap-2">
                <button type="button" className="btn btn-quiet btn-sm" onClick={() => onNavigate((current - 1 + count) % count)} aria-label="Previous image">
                  Previous
                </button>
                <button type="button" className="btn btn-quiet btn-sm" onClick={() => onNavigate((current + 1) % count)} aria-label="Next image">
                  Next
                </button>
              </div>
            ) : (
              <span />
            )}
            <button type="button" className="btn btn-ghost btn-sm" onClick={onClose}>
              Close
            </button>
          </div>
        </>
      )}
    </Modal>,
    document.body,
  );
}
