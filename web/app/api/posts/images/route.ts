import { streamUploadToBackend } from "@/lib/media-proxy";

export async function POST(req: Request) {
  return streamUploadToBackend(req, "/posts/images");
}
