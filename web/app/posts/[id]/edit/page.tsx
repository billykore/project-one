import { Metadata } from "next";
import { notFound } from "next/navigation";
import { cookies } from "next/headers";
import { serverFetch } from "@/lib/server-fetch";
import { ApiError, handleApiResponse } from "@/lib/errors";
import type { Post } from "@/lib/types/post.types";
import { EditPostForm } from "@/components/posts/edit-post-form";
import Navbar from "@/components/layout/navbar";
import SiteFooter from "@/components/layout/site-footer";

export const metadata: Metadata = {
  title: "Edit post | Project One",
};

interface PageProps {
  params: Promise<{ id: string }>;
}

async function getPost(id: string): Promise<Post> {
  try {
    return await handleApiResponse<Post>(await serverFetch(`/api/posts/${id}`));
  } catch (err) {
    if (err instanceof ApiError && (err.status === 404 || err.status === 400)) notFound();
    throw err;
  }
}

export default async function EditPostPage({ params }: PageProps) {
  const { id } = await params;
  const post = await getPost(id);
  // The same username cookie the post page uses to show author-only controls.
  // It only decides what to render: the API refuses edits by anyone else (403).
  const viewer = (await cookies()).get("username")?.value;
  if (!viewer || viewer !== post.author) notFound();

  return (
    <div className="flex min-h-screen flex-col bg-paper">
      <Navbar pageTitle="Edit" />
      <main className="flex flex-1 items-start justify-center px-4 py-8 sm:px-6 sm:py-12">
        <EditPostForm post={{ id: post.id, title: post.title, content: post.content, images: post.images }} />
      </main>
      <SiteFooter />
    </div>
  );
}
