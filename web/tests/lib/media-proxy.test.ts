import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MAX_UPLOAD_BODY, streamMediaFromBackend, streamUploadToBackend } from "@/lib/media-proxy";

const ID = "0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11";

describe("streamUploadToBackend", () => {
  beforeEach(() => vi.stubGlobal("fetch", vi.fn()));
  afterEach(() => vi.unstubAllGlobals());

  function upload(headers: Record<string, string>) {
    return new Request("http://localhost:3000/api/posts/images", { method: "POST", headers, body: "--b\r\n...", duplex: "half" } as RequestInit);
  }

  it("streams the body with the original boundary and cookie", async () => {
    vi.mocked(global.fetch).mockResolvedValue(new Response(JSON.stringify({ upload_id: ID }), { status: 201, headers: { "Content-Type": "application/json" } }));

    const res = await streamUploadToBackend(
      upload({ "Content-Type": "multipart/form-data; boundary=b", "Content-Length": "9", Cookie: "access_token=t" }),
      "/posts/images",
    );

    expect(res.status).toBe(201);
    expect(await res.json()).toEqual({ upload_id: ID });
    const [url, init] = vi.mocked(global.fetch).mock.calls[0];
    expect(url).toBe("http://localhost:8080/posts/images");
    const sent = init as RequestInit & { duplex?: string; headers: Record<string, string> };
    expect(sent.headers["Content-Type"]).toBe("multipart/form-data; boundary=b");
    expect(sent.headers["Cookie"]).toBe("access_token=t");
    expect(sent.duplex).toBe("half");
    expect(sent.body).toBeInstanceOf(ReadableStream);
  });

  it("rejects an oversized declared body before contacting the backend", async () => {
    const res = await streamUploadToBackend(upload({ "Content-Type": "multipart/form-data; boundary=b", "Content-Length": String(MAX_UPLOAD_BODY + 1) }), "/posts/images");
    expect(res.status).toBe(413);
    expect((await res.json()).detail).toBe("Images must be 5 MB or smaller.");
    expect(global.fetch).not.toHaveBeenCalled();
  });

  it("passes backend problems through and answers 502 when unreachable", async () => {
    vi.mocked(global.fetch).mockResolvedValueOnce(new Response(JSON.stringify({ status: 415 }), { status: 415, headers: { "Content-Type": "application/problem+json" } }));
    const rejected = await streamUploadToBackend(upload({ "Content-Type": "multipart/form-data; boundary=b" }), "/posts/images");
    expect(rejected.status).toBe(415);
    expect(rejected.headers.get("Content-Type")).toBe("application/problem+json");

    vi.mocked(global.fetch).mockRejectedValueOnce(new TypeError("fetch failed"));
    const unreachable = await streamUploadToBackend(upload({ "Content-Type": "multipart/form-data; boundary=b" }), "/posts/images");
    expect(unreachable.status).toBe(502);
  });
});

describe("streamMediaFromBackend", () => {
  beforeEach(() => vi.stubGlobal("fetch", vi.fn()));
  afterEach(() => vi.unstubAllGlobals());

  const get = (headers: Record<string, string> = {}) => new Request(`http://localhost:3000/api/media/images/${ID}/thumb`, { headers });

  it("streams image bytes with the cache headers and without cookies", async () => {
    vi.mocked(global.fetch).mockResolvedValue(
      new Response(new Uint8Array([1, 2, 3]), {
        status: 200,
        headers: { "Content-Type": "image/jpeg", "Content-Length": "3", ETag: `"${ID}-thumb"`, "Cache-Control": "public, max-age=60", "X-Content-Type-Options": "nosniff", "Set-Cookie": "x=y" },
      }),
    );

    const res = await streamMediaFromBackend(get({ Cookie: "access_token=secret" }), ID, "thumb");

    expect(res.status).toBe(200);
    expect(res.headers.get("Content-Type")).toBe("image/jpeg");
    expect(res.headers.get("ETag")).toBe(`"${ID}-thumb"`);
    expect(res.headers.get("Cache-Control")).toBe("public, max-age=60");
    expect(res.headers.get("X-Content-Type-Options")).toBe("nosniff");
    expect(res.headers.get("Set-Cookie")).toBeNull();
    expect(new Uint8Array(await res.arrayBuffer())).toEqual(new Uint8Array([1, 2, 3]));
    const init = vi.mocked(global.fetch).mock.calls[0][1] as RequestInit & { headers: Record<string, string> };
    expect(init.headers["Cookie"]).toBeUndefined();
  });

  it("forwards If-None-Match and returns 304 without a body", async () => {
    vi.mocked(global.fetch).mockResolvedValue(new Response(null, { status: 304, headers: { ETag: `"${ID}-thumb"` } }));
    const res = await streamMediaFromBackend(get({ "If-None-Match": `"${ID}-thumb"` }), ID, "thumb");
    expect(res.status).toBe(304);
    const init = vi.mocked(global.fetch).mock.calls[0][1] as RequestInit & { headers: Record<string, string> };
    expect(init.headers["If-None-Match"]).toBe(`"${ID}-thumb"`);
  });

  it.each([
    ["not-a-uuid", "thumb"],
    ["../../etc/passwd", "thumb"],
    [ID, "huge"],
  ])("answers 404 for id %s variant %s without contacting the backend", async (id, variant) => {
    const res = await streamMediaFromBackend(get(), id, variant);
    expect(res.status).toBe(404);
    expect(global.fetch).not.toHaveBeenCalled();
  });
});

describe("discardUploadAtBackend", () => {
  beforeEach(() => vi.stubGlobal("fetch", vi.fn()));
  afterEach(() => vi.unstubAllGlobals());
  const del = () => new Request(`http://localhost:3000/api/posts/images/${ID}`, { method: "DELETE", headers: { Cookie: "access_token=t" } });

  it("relays 204 No Content and forwards the cookie", async () => {
    const { discardUploadAtBackend } = await import("@/lib/media-proxy");
    vi.mocked(global.fetch).mockResolvedValue(new Response(null, { status: 204 }));
    const res = await discardUploadAtBackend(del(), ID);
    expect(res.status).toBe(204);
    const [url, init] = vi.mocked(global.fetch).mock.calls[0];
    expect(url).toBe(`http://localhost:8080/posts/images/${ID}`);
    expect((init as RequestInit & { headers: Record<string, string> }).headers.Cookie).toBe("access_token=t");
  });

  it("passes a 404 problem through and rejects malformed ids locally", async () => {
    const { discardUploadAtBackend } = await import("@/lib/media-proxy");
    vi.mocked(global.fetch).mockResolvedValue(new Response(JSON.stringify({ status: 404 }), { status: 404, headers: { "Content-Type": "application/problem+json" } }));
    expect((await discardUploadAtBackend(del(), ID)).status).toBe(404);
    expect((await discardUploadAtBackend(del(), "../x")).status).toBe(404);
    expect(global.fetch).toHaveBeenCalledTimes(1);
  });
});
