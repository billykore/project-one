import { z } from "zod";

const postImageInputSchema = z.object({
  upload_id: z.uuid(),
  alt_text: z.string().optional(),
});

export const createPostSchema = z
  .object({
    title: z.string().trim().min(1, "Title is required"),
    content: z.string().trim(),
    tags: z.string().optional(),
    images: z.array(postImageInputSchema).max(4, "A post can have at most 4 images").default([]),
  })
  .superRefine((value, ctx) => {
    // Text is optional once a post has an image; text-only posts keep today's rules.
    if (value.images.length > 0) return;
    if (value.content.length < 1) {
      ctx.addIssue({ code: "custom", path: ["content"], message: "Content is required" });
    } else if (value.content.length < 10) {
      ctx.addIssue({ code: "custom", path: ["content"], message: "Content must be at least 10 characters long" });
    }
  });

export type CreatePostFormData = z.infer<typeof createPostSchema>;

export interface FormState {
  errors?: {
    title?: string[];
    content?: string[];
    tags?: string[];
    general?: string[];
  };
  message?: string | null;
}

export interface CreatePostResponse {
  id: number;
  message: string;
}
