"use client";

import React, { useCallback, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { handleApiResponse } from "@/lib/errors";
import { discardPostImage, problemMessage } from "@/lib/post-images-api";
import type { Post } from "@/lib/types/post.types";
import { InputField } from "@/components/ui/input";
import { Spinner } from "@/components/ui/modal";
import { ImageComposer, type ComposerEntry, type ComposerState } from "@/components/posts/image-composer";

interface EditPostFormProps {
  post: Pick<Post, "id" | "title" | "content" | "images">;
}

/** The PUT body: always the complete, ordered image list. */
export function editPayload(title: string, content: string, entries: ComposerEntry[]) {
  return {
    title,
    content,
    images: entries.map((entry) => {
      const ref = entry.id ? { id: entry.id } : { upload_id: entry.upload_id };
      return entry.alt_text ? { ...ref, alt_text: entry.alt_text } : ref;
    }),
  };
}

export function EditPostForm({ post }: EditPostFormProps) {
  const router = useRouter();
  const [title, setTitle] = useState(post.title);
  const [content, setContent] = useState(post.content);
  const [images, setImages] = useState<ComposerState>({ entries: [], blocking: false });
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const onImagesChange = useCallback((next: ComposerState) => setImages(next), []);

  const onSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (images.blocking || saving) return;
    setSaving(true);
    setError(null);
    try {
      await handleApiResponse(
        await fetch(`/api/posts/${post.id}`, {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(editPayload(title, content, images.entries)),
        }),
      );
      router.push(`/posts/${post.id}`);
      router.refresh();
    } catch (err) {
      // Everything the author entered stays in place (FR-004, FR-025).
      setError(problemMessage(err));
      setSaving(false);
    }
  };

  // Abandoning the edit leaves the post as it was; uploads made during it are
  // discarded right away instead of waiting for the 24-hour cleanup.
  const onCancel = () => {
    for (const entry of images.entries) {
      if (entry.upload_id) void discardPostImage(entry.upload_id).catch(() => undefined);
    }
  };

  return (
    <div className="panel w-full max-w-2xl p-6 sm:p-9">
      <header className="border-b border-rule pb-6">
        <p className="meta">Revision</p>
        <h1 className="mt-2 text-3xl font-semibold text-ink">Edit post</h1>
      </header>

      <form onSubmit={onSubmit} className="mt-7 space-y-6" noValidate>
        <InputField label="Title" id="title" type="text" value={title} onChange={(e) => setTitle(e.target.value)} />

        <div className="space-y-1.5">
          <label htmlFor="content" className="meta block">
            Post
          </label>
          <textarea id="content" name="content" className="field" rows={10} value={content} onChange={(e) => setContent(e.target.value)} />
        </div>

        <ImageComposer existingImages={post.images ?? []} onChange={onImagesChange} />

        {error && (
          <p className="notice notice-bad enter" role="alert">
            {error}
          </p>
        )}

        <div className="flex items-center justify-end gap-2 border-t border-rule pt-6">
          <Link href={`/posts/${post.id}`} className="btn btn-quiet btn-lg" onClick={onCancel}>
            Cancel
          </Link>
          <button type="submit" disabled={saving || images.blocking} className="btn btn-primary btn-lg">
            {saving && <Spinner />}
            {saving ? "Saving" : "Save changes"}
          </button>
        </div>
      </form>
    </div>
  );
}
