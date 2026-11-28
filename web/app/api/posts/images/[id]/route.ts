import { discardUploadAtBackend } from "@/lib/media-proxy";

export async function DELETE(req: Request, { params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return discardUploadAtBackend(req, id);
}
