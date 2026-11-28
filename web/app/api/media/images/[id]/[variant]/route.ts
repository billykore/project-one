import { streamMediaFromBackend } from "@/lib/media-proxy";

export async function GET(req: Request, { params }: { params: Promise<{ id: string; variant: string }> }) {
  const { id, variant } = await params;
  return streamMediaFromBackend(req, id, variant);
}
