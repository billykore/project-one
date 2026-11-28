"use server";

import { redirect } from "next/navigation";
import { revalidatePath } from "next/cache";
import { serverFetch } from "@/lib/server-fetch";
import { ApiError, handleApiResponse } from "@/lib/errors";
import { createPostSchema, FormState, CreatePostResponse } from "@/lib/types/create-post.types";
import { problemMessage } from "@/lib/post-images-api";

/** The composer submits the ordered image list as JSON in a hidden field. */
function parseImages(value: FormDataEntryValue | null): unknown {
  if (typeof value !== "string" || value === "") return [];
  try {
    return JSON.parse(value);
  } catch {
    return null;
  }
}

export async function createPostAction(
  prevState: FormState,
  formData: FormData
): Promise<FormState> {
  const validatedFields = createPostSchema.safeParse({
    title: formData.get("title"),
    content: formData.get("content") ?? "",
    tags: formData.get("tags"),
    images: parseImages(formData.get("images")),
  });

  if (!validatedFields.success) {
    const issue = validatedFields.error.issues
    if (issue.length > 0) {
      return {
        message: issue[0].message,
      };
    }
    return {
      message: "Missing Fields. Failed to Create Post.",
    };
  }

  const { title, content, tags, images } = validatedFields.data;

  // Transform tags string to string array
  const tagArray = tags
    ? tags
        .split(",")
        .map((t: string) => t.trim())
        .filter((t: string) => t !== "")
    : [];

  try {
    const res = await serverFetch("/api/posts", {
      method: "POST",
      body: JSON.stringify(images.length > 0 ? { title, content, tags: tagArray, images } : { title, content, tags: tagArray }),
    });
    await handleApiResponse<CreatePostResponse>(res);
  } catch (err) {
    if (err instanceof ApiError) {
      if (err.status === 401) {
        redirect("/login");
      }
      return {
        message: problemMessage(err) || "Backend error. Failed to Create Post.",
      };
    }
    return {
      message: "Failed to Create Post.",
    };
  }

  revalidatePath("/posts");
  redirect("/posts");
}
