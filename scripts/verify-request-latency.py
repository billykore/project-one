#!/usr/bin/env python3
"""Verify authenticated Project One read/write p95 latency budgets.

With --images, also verify the post-image budgets (feature 009): image post
reads and media first bytes under 200 ms, creating a post with an attached
upload under 500 ms, and processing a 12-megapixel upload within 2 s. The
account needs the post-images feature flag enabled.
"""

import argparse
import http.cookiejar
import json
import math
import os
import sys
import time
import urllib.error
import urllib.request
import uuid
import struct
import zlib


def percentile_95(values):
    """Return the nearest-rank 95th percentile."""
    return sorted(values)[max(0, math.ceil(0.95 * len(values)) - 1)]


def request(opener, url, method="GET", body=None, timeout=5.0):
    data = None if body is None else json.dumps(body).encode("utf-8")
    headers = {"Content-Type": "application/json"} if data is not None else {}
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    started = time.perf_counter()
    try:
        with opener.open(req, timeout=timeout) as response:
            response.read()
            status = response.status
    except urllib.error.HTTPError as error:
        error.read()
        status = error.code
    return status, (time.perf_counter() - started) * 1000


def synthetic_png(width=4000, height=3000):
    """A 12-megapixel gradient PNG: costly to decode, small to send."""
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)
    row = bytes([0]) + bytes((x * 255 // width) for x in range(width) for _ in range(3))
    raw = row * height
    header = struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header) + chunk(b"IDAT", zlib.compress(raw, 6)) + chunk(b"IEND", b"")


def upload(opener, base, data, timeout=30.0):
    boundary = uuid.uuid4().hex
    body = (
        ("--%s\r\nContent-Disposition: form-data; name=\"file\"; filename=\"latency.png\"\r\n"
         "Content-Type: image/png\r\n\r\n" % boundary).encode() + data + ("\r\n--%s--\r\n" % boundary).encode()
    )
    req = urllib.request.Request(base + "/posts/images", data=body, method="POST",
                                 headers={"Content-Type": "multipart/form-data; boundary=" + boundary})
    started = time.perf_counter()
    try:
        with opener.open(req, timeout=timeout) as response:
            payload = json.loads(response.read() or b"{}")
            status = response.status
    except urllib.error.HTTPError as error:
        error.read()
        return error.code, (time.perf_counter() - started) * 1000, None
    return status, (time.perf_counter() - started) * 1000, payload.get("upload_id")


def first_byte_ms(opener, url, timeout=5.0):
    started = time.perf_counter()
    with opener.open(urllib.request.Request(url), timeout=timeout) as response:
        response.read(1)
        elapsed = (time.perf_counter() - started) * 1000
        response.read()
        return response.status, elapsed


def verify_images(opener, base, samples):
    """Measure the post-image budgets; returns a list of failure messages."""
    image = synthetic_png()
    upload_samples = max(2, min(samples, 5))  # stays far below the 20-pending cap
    uploads, creates, reads, feeds, media = [], [], [], [], []
    post_id = image_path = None
    for sequence in range(upload_samples):
        status, elapsed, upload_id = upload(opener, base, image)
        if status != 201:
            return ["image upload returned HTTP %d (is the post-images flag enabled?)" % status]
        uploads.append(elapsed)
        status, elapsed = request(opener, base + "/posts", "POST", {
            "title": "Image latency acceptance %d" % sequence,
            "images": [{"upload_id": upload_id, "alt_text": "Synthetic gradient"}],
        })
        if status != 201:
            return ["image post create returned HTTP %d" % status]
        creates.append(elapsed)
    with opener.open(base + "/posts?limit=1") as response:
        newest = json.loads(response.read())["data"][0]
        post_id, image_path = newest["id"], newest["images"][0]["urls"]["thumb"]
    for _ in range(samples):
        reads.append(request(opener, base + "/posts/%d" % post_id)[1])
        feeds.append(request(opener, base + "/feeds?limit=10")[1])
        media.append(first_byte_ms(opener, base + image_path)[1])

    budgets = [
        ("image upload (12 MP) processing", uploads, 2000),
        ("create post with an image", creates, 500),
        ("image post read", reads, 200),
        ("feed read", feeds, 200),
        ("media first byte", media, 200),
    ]
    failures = []
    for name, values, budget in budgets:
        p95 = percentile_95(values)
        print("%s p95: %.2f ms (must be < %d ms)" % (name, p95, budget))
        if p95 >= budget:
            failures.append(name)
    return failures


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base-url", default=os.getenv("API_BASE_URL", "http://localhost:8080"))
    parser.add_argument("--samples", type=int, default=int(os.getenv("LATENCY_SAMPLES", "20")))
    parser.add_argument("--email", default=os.getenv("PROJECT1_EMAIL"))
    parser.add_argument("--password", default=os.getenv("PROJECT1_PASSWORD"))
    parser.add_argument("--images", action="store_true", help="also verify the post-image latency budgets")
    args = parser.parse_args()
    if not args.email or not args.password:
        parser.error("set PROJECT1_EMAIL and PROJECT1_PASSWORD (or pass --email and --password)")
    if args.samples < 2:
        parser.error("--samples must be at least 2")

    base = args.base_url.rstrip("/")
    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    status, _ = request(opener, base + "/auth/login", "POST", {"email": args.email, "password": args.password})
    if status != 200:
        raise SystemExit("FAIL: login returned HTTP %d" % status)

    reads = []
    writes = []
    run_id = int(time.time() * 1000)
    for sequence in range(args.samples):
        status, elapsed = request(opener, base + "/notifications")
        if status != 200:
            raise SystemExit("FAIL: authenticated read returned HTTP %d" % status)
        reads.append(elapsed)

        status, elapsed = request(
            opener,
            base + "/posts",
            "POST",
            {
                "title": "Latency acceptance %d-%d" % (run_id, sequence),
                "content": "Representative authenticated write latency sample.",
                "tags": ["acceptance"],
            },
        )
        if status != 201:
            raise SystemExit("FAIL: authenticated write returned HTTP %d" % status)
        writes.append(elapsed)

    read_p95 = percentile_95(reads)
    write_p95 = percentile_95(writes)
    print("authenticated read p95: %.2f ms (must be < 200 ms)" % read_p95)
    print("authenticated write p95: %.2f ms (must be < 500 ms)" % write_p95)
    if read_p95 >= 200 or write_p95 >= 500:
        print("FAIL: request latency budget exceeded", file=sys.stderr)
        return 1
    if args.images:
        failures = verify_images(opener, base, args.samples)
        if failures:
            print("FAIL: image latency budget exceeded: " + ", ".join(failures), file=sys.stderr)
            return 1
    print("Request latency check passed")
    return 0


if __name__ == "__main__":
    sys.exit(main())
