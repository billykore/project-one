"use client";

import React, { useCallback, useEffect, useId, useRef, useState } from "react";
import Image from "next/image";
import { useFeatureFlag } from "@/hooks/use-feature-flag";
import {
  ACCEPTED_IMAGE_TYPES,
  MAX_ALT_TEXT,
  MAX_IMAGES_PER_POST,
  checkImageFile,
  countCodePoints,
  imageCheckMessage,
} from "@/lib/image-validation";
import { discardPostImage, problemMessage, uploadPostImage } from "@/lib/post-images-api";
import type { PostImage } from "@/lib/types/post.types";
import { Spinner } from "@/components/ui/modal";

/** One entry of the desired image list: an existing image (id) or a new upload (upload_id). */
export interface ComposerEntry {
  id?: string;
  upload_id?: string;
  alt_text: string;
}

export interface ComposerState {
  entries: ComposerEntry[];
  /** True while any image is uploading, failed, or has alt text over the limit. */
  blocking: boolean;
}

type UploadStatus = "uploading" | "ready" | "failed";

type Item =
  | { key: string; kind: "existing"; id: string; previewUrl: string; altText: string }
  | { key: string; kind: "upload"; file: File; previewUrl: string; altText: string; status: UploadStatus; uploadId?: string; error?: string };

interface ImageComposerProps {
  /** Images already on the post (edit mode). */
  existingImages?: PostImage[];
  onChange: (state: ComposerState) => void;
}

let nextKey = 0;
const newKey = () => `img-${++nextKey}`;

function toState(items: Item[]): ComposerState {
  const entries: ComposerEntry[] = [];
  let blocking = false;
  for (const item of items) {
    if (countCodePoints(item.altText) > MAX_ALT_TEXT) blocking = true;
    if (item.kind === "existing") {
      entries.push({ id: item.id, alt_text: item.altText.trim() });
    } else if (item.status === "ready" && item.uploadId) {
      entries.push({ upload_id: item.uploadId, alt_text: item.altText.trim() });
    } else {
      blocking = true;
    }
  }
  return { entries, blocking };
}

export function ImageComposer({ existingImages = [], onChange }: ImageComposerProps) {
  const { enabled: canAdd } = useFeatureFlag("post-images");
  const [items, setItems] = useState<Item[]>(() =>
    existingImages.map((image) => ({
      key: newKey(),
      kind: "existing" as const,
      id: image.id,
      previewUrl: `/api${image.urls.thumb}`,
      altText: image.alt_text ?? "",
    })),
  );
  const [rejections, setRejections] = useState<string[]>([]);
  const [announcement, setAnnouncement] = useState("");
  const inputId = useId();
  const objectUrls = useRef(new Set<string>());
  const controllers = useRef(new Map<string, AbortController>());

  useEffect(() => {
    onChange(toState(items));
  }, [items, onChange]);

  // Revoke local previews and cancel in-flight uploads when the composer goes away.
  useEffect(() => {
    const urls = objectUrls.current;
    const inflight = controllers.current;
    return () => {
      urls.forEach((url) => URL.revokeObjectURL(url));
      urls.clear();
      inflight.forEach((controller) => controller.abort());
    };
  }, []);

  const updateItem = useCallback((key: string, patch: Partial<Extract<Item, { kind: "upload" }>>) => {
    setItems((current) => current.map((item) => (item.key === key && item.kind === "upload" ? { ...item, ...patch } : item)));
  }, []);

  const startUpload = useCallback(
    (key: string, file: File) => {
      const controller = new AbortController();
      controllers.current.set(key, controller);
      updateItem(key, { status: "uploading", error: undefined });
      uploadPostImage(file, controller.signal)
        .then((upload) => {
          updateItem(key, { status: "ready", uploadId: upload.upload_id });
          setAnnouncement(`${file.name} uploaded.`);
        })
        .catch((error: unknown) => {
          if (controller.signal.aborted) return;
          const message = problemMessage(error);
          updateItem(key, { status: "failed", error: message });
          setAnnouncement(`${file.name} failed to upload. ${message}`);
        })
        .finally(() => controllers.current.delete(key));
    },
    [updateItem],
  );

  const addFiles = async (files: File[]) => {
    const messages: string[] = [];
    let room = MAX_IMAGES_PER_POST - items.length;
    const accepted: Item[] = [];
    for (const file of files) {
      if (room <= 0) {
        messages.push(`"${file.name}" wasn't added. A post can have at most ${MAX_IMAGES_PER_POST} images.`);
        continue;
      }
      const check = await checkImageFile(file);
      if (!check.ok) {
        messages.push(imageCheckMessage(check.reason, file.name));
        continue;
      }
      const previewUrl = URL.createObjectURL(file);
      objectUrls.current.add(previewUrl);
      accepted.push({ key: newKey(), kind: "upload", file, previewUrl, altText: "", status: "uploading" });
      room--;
    }
    setRejections(messages);
    if (accepted.length > 0) {
      setItems((current) => [...current, ...accepted]);
      for (const item of accepted) {
        if (item.kind === "upload") startUpload(item.key, item.file);
      }
      setAnnouncement(`${accepted.length} image${accepted.length === 1 ? "" : "s"} added. Uploading.`);
    }
  };

  const onFilesSelected = (event: React.ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(event.target.files ?? []);
    event.target.value = "";
    if (files.length > 0) void addFiles(files);
  };

  const remove = (key: string) => {
    const index = items.findIndex((item) => item.key === key);
    const item = items[index];
    if (!item) return;
    if (item.kind === "upload") {
      controllers.current.get(key)?.abort();
      URL.revokeObjectURL(item.previewUrl);
      objectUrls.current.delete(item.previewUrl);
      if (item.uploadId) void discardPostImage(item.uploadId).catch(() => undefined);
    }
    setItems((current) => current.filter((candidate) => candidate.key !== key));
    setAnnouncement(`Image ${index + 1} removed.`);
  };

  const move = (key: string, delta: -1 | 1) => {
    const from = items.findIndex((item) => item.key === key);
    const to = from + delta;
    if (from < 0 || to < 0 || to >= items.length) return;
    const next = [...items];
    [next[from], next[to]] = [next[to], next[from]];
    setItems(next);
    setAnnouncement(`Image moved to position ${to + 1} of ${next.length}.`);
  };

  const setAltText = (key: string, altText: string) => {
    setItems((current) => current.map((item) => (item.key === key ? { ...item, altText } : item)));
  };

  if (!canAdd && items.length === 0) return null;

  return (
    <fieldset className="space-y-3">
      <legend className="meta block">Images</legend>
      {canAdd && (
        <div>
          <label htmlFor={inputId} className="btn btn-quiet btn-sm cursor-pointer">
            Add images
          </label>
          <input
            id={inputId}
            type="file"
            accept={ACCEPTED_IMAGE_TYPES}
            multiple
            className="sr-only"
            onChange={onFilesSelected}
            disabled={items.length >= MAX_IMAGES_PER_POST}
            aria-describedby={`${inputId}-hint`}
          />
          <p id={`${inputId}-hint`} className="meta mt-1.5 normal-case">
            Up to {MAX_IMAGES_PER_POST} JPEG, PNG, or WebP images, 5 MB each.
          </p>
        </div>
      )}

      {rejections.length > 0 && (
        <ul className="notice notice-bad space-y-1" role="alert">
          {rejections.map((message) => (
            <li key={message}>{message}</li>
          ))}
        </ul>
      )}

      {items.length > 0 && (
        <ol className="space-y-3">
          {items.map((item, index) => {
            const altId = `${inputId}-alt-${item.key}`;
            const count = countCodePoints(item.altText);
            const tooLong = count > MAX_ALT_TEXT;
            const label = `Image ${index + 1} of ${items.length}`;
            return (
              <li key={item.key} aria-label={label} className="panel flex flex-col gap-3 p-3 sm:flex-row">
                <div className="relative h-24 w-24 shrink-0 overflow-hidden bg-sunken">
                  <Image src={item.previewUrl} alt={`Preview of image ${index + 1}`} fill unoptimized sizes="96px" className="object-cover" />
                  {item.kind === "upload" && item.status === "uploading" && (
                    <span className="absolute inset-0 grid place-items-center bg-paper/70">
                      <Spinner />
                    </span>
                  )}
                </div>
                <div className="flex-1 space-y-2">
                  {item.kind === "upload" && item.status === "failed" && (
                    <p className="notice notice-bad" role="status">
                      {item.error}
                    </p>
                  )}
                  <div className="space-y-1">
                    <label htmlFor={altId} className="meta block">
                      Alt text for image {index + 1} (optional)
                    </label>
                    <textarea
                      id={altId}
                      className="field"
                      rows={2}
                      value={item.altText}
                      onChange={(event) => setAltText(item.key, event.target.value)}
                      aria-invalid={tooLong ? "true" : "false"}
                      aria-describedby={`${altId}-count${tooLong ? ` ${altId}-error` : ""}`}
                      placeholder="Describe the image for people using screen readers"
                    />
                    <div className="flex justify-between gap-2">
                      {tooLong ? (
                        <p id={`${altId}-error`} className="text-sm text-ember">
                          Alt text for image {index + 1} must be {MAX_ALT_TEXT} characters or fewer.
                        </p>
                      ) : (
                        <span />
                      )}
                      <span id={`${altId}-count`} className="meta normal-case">
                        {count}/{MAX_ALT_TEXT}
                      </span>
                    </div>
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <button type="button" className="btn btn-ghost btn-sm" onClick={() => move(item.key, -1)} disabled={index === 0} aria-label={`Move image ${index + 1} earlier`}>
                      Move earlier
                    </button>
                    <button type="button" className="btn btn-ghost btn-sm" onClick={() => move(item.key, 1)} disabled={index === items.length - 1} aria-label={`Move image ${index + 1} later`}>
                      Move later
                    </button>
                    {item.kind === "upload" && item.status === "failed" && (
                      <button type="button" className="btn btn-quiet btn-sm" onClick={() => startUpload(item.key, item.file)} aria-label={`Retry uploading image ${index + 1}`}>
                        Retry
                      </button>
                    )}
                    <button type="button" className="btn btn-ghost btn-sm" onClick={() => remove(item.key)} aria-label={`Remove image ${index + 1}`}>
                      Remove
                    </button>
                  </div>
                </div>
              </li>
            );
          })}
        </ol>
      )}

      <p className="sr-only" aria-live="polite" role="status">
        {announcement}
      </p>
    </fieldset>
  );
}
