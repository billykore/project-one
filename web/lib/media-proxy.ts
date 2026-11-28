// Streaming BFF helpers for post images. Unlike proxyToBackend (JSON only),
// these pass request and response bodies through without buffering them.

const BACKEND_URL = process.env.API_URL || "http://localhost:8080";

/** One maximum-size image (5 MB) plus multipart framing. */
export const MAX_UPLOAD_BODY = 5 * 1024 * 1024 + 64 * 1024;

const IMAGE_VARIANTS = new Set(["thumb", "display", "full"]);
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const PASSTHROUGH_MEDIA_HEADERS = [
  "content-type",
  "content-length",
  "etag",
  "cache-control",
  "x-content-type-options",
  "content-disposition",
];

function problem(status: number, slug: string, title: string, detail: string, instance: string): Response {
  return Response.json(
    { type: `about:blank#${slug}`, title, status, detail, instance },
    { status, headers: { "Content-Type": "application/problem+json" } },
  );
}

/**
 * Forwards a multipart upload to the Go API as a stream, keeping the original
 * Content-Type (with its boundary) and the session cookie.
 */
export async function streamUploadToBackend(req: Request, backendPath: string): Promise<Response> {
  const declaredLength = Number(req.headers.get("content-length"));
  if (Number.isFinite(declaredLength) && declaredLength > MAX_UPLOAD_BODY) {
    return problem(413, "image-too-large", "Content Too Large", "Images must be 5 MB or smaller.", "/api" + backendPath);
  }

  const headers: Record<string, string> = {};
  const contentType = req.headers.get("content-type");
  if (contentType) headers["Content-Type"] = contentType;
  const contentLength = req.headers.get("content-length");
  if (contentLength) headers["Content-Length"] = contentLength;
  const cookie = req.headers.get("cookie");
  if (cookie) headers["Cookie"] = cookie;

  let backend: Response;
  try {
    backend = await fetch(`${BACKEND_URL}${backendPath}`, {
      method: "POST",
      headers,
      body: req.body,
      // Required by Node's fetch to send a streamed request body.
      duplex: "half",
    } as RequestInit & { duplex: "half" });
  } catch {
    return Response.json({ error: "Unable to connect to the server" }, { status: 502 });
  }

  const responseHeaders = new Headers();
  const backendType = backend.headers.get("content-type");
  if (backendType) responseHeaders.set("Content-Type", backendType);
  const retryAfter = backend.headers.get("retry-after");
  if (retryAfter) responseHeaders.set("Retry-After", retryAfter);
  return new Response(backend.body, { status: backend.status, headers: responseHeaders });
}

/**
 * Streams a public post image from the Go API. No cookies are forwarded:
 * image bytes are public once attached, and pending uploads are never served.
 */
export async function streamMediaFromBackend(req: Request, id: string, variant: string): Promise<Response> {
  if (!UUID.test(id) || !IMAGE_VARIANTS.has(variant)) {
    return problem(404, "not-found", "Not Found", "Image not found", new URL(req.url).pathname);
  }

  const headers: Record<string, string> = {};
  const ifNoneMatch = req.headers.get("if-none-match");
  if (ifNoneMatch) headers["If-None-Match"] = ifNoneMatch;

  let backend: Response;
  try {
    backend = await fetch(`${BACKEND_URL}/media/images/${id}/${variant}`, { method: "GET", headers, cache: "no-store" });
  } catch {
    return Response.json({ error: "Unable to connect to the server" }, { status: 502 });
  }

  const responseHeaders = new Headers();
  for (const name of PASSTHROUGH_MEDIA_HEADERS) {
    const value = backend.headers.get(name);
    if (value) responseHeaders.set(name, value);
  }
  const body = backend.status === 304 ? null : backend.body;
  return new Response(body, { status: backend.status, headers: responseHeaders });
}

/**
 * Forwards DELETE /posts/images/{id} with the session cookie. Unlike
 * proxyToBackend it relays a 204 No Content without inventing a body.
 */
export async function discardUploadAtBackend(req: Request, id: string): Promise<Response> {
  if (!UUID.test(id)) {
    return problem(404, "not-found", "Not Found", "Image not found", new URL(req.url).pathname);
  }
  const cookie = req.headers.get("cookie");
  let backend: Response;
  try {
    backend = await fetch(`${BACKEND_URL}/posts/images/${id}`, { method: "DELETE", headers: cookie ? { Cookie: cookie } : {} });
  } catch {
    return Response.json({ error: "Unable to connect to the server" }, { status: 502 });
  }
  if (backend.status === 204) return new Response(null, { status: 204 });
  const headers = new Headers();
  const type = backend.headers.get("content-type");
  if (type) headers.set("Content-Type", type);
  return new Response(backend.body, { status: backend.status, headers });
}
