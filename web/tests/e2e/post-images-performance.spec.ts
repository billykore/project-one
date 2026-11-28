import { expect, test, type Page } from "@playwright/test";

// SC-004: on a feed page of image posts, the first post's title must become
// visible no more than 0.5 s later than on a text-only page, and images must
// not shift the layout (cumulative layout shift < 0.1). Needs a live backend
// whose E2E account follows authors with ≥20 image posts and ≥20 text posts:
//
//   E2E_BACKEND=1 E2E_EMAIL=... E2E_PASSWORD=... \
//   E2E_IMAGE_FEED_PATH=/ E2E_TEXT_FEED_PATH=/posts npx playwright test tests/e2e/post-images-performance.spec.ts
const enabled = process.env.E2E_BACKEND === "1";

test.describe("Post images performance", () => {
  test.skip(!enabled, "Set E2E_BACKEND=1 with seeded image and text-only feeds to run");

  async function login(page: Page) {
    await page.goto("/login");
    await page.getByLabel("Email address").fill(process.env.E2E_EMAIL ?? "");
    await page.locator("#password").fill(process.env.E2E_PASSWORD ?? "");
    await Promise.all([page.waitForURL((url) => !url.pathname.startsWith("/login")), page.getByRole("button", { name: "Sign in" }).click()]);
  }

  async function measure(page: Page, path: string) {
    await page.addInitScript(() => {
      (window as unknown as { __cls: number }).__cls = 0;
      new PerformanceObserver((list) => {
        for (const entry of list.getEntries() as (PerformanceEntry & { value: number; hadRecentInput: boolean })[]) {
          if (!entry.hadRecentInput) (window as unknown as { __cls: number }).__cls += entry.value;
        }
      }).observe({ type: "layout-shift", buffered: true });
    });
    const started = Date.now();
    await page.goto(path);
    await expect(page.locator("article h3").first()).toBeVisible();
    const titleVisibleMs = Date.now() - started;
    await page.waitForLoadState("networkidle");
    const cls = await page.evaluate(() => (window as unknown as { __cls: number }).__cls);
    return { titleVisibleMs, cls };
  }

  test("image posts do not delay text or shift the layout", async ({ page }) => {
    await login(page);
    const text = await measure(page, process.env.E2E_TEXT_FEED_PATH ?? "/posts");
    const images = await measure(page, process.env.E2E_IMAGE_FEED_PATH ?? "/");
    console.log(`title visible: text-only ${text.titleVisibleMs} ms, with images ${images.titleVisibleMs} ms; CLS ${images.cls.toFixed(3)}`);
    expect(images.titleVisibleMs - text.titleVisibleMs).toBeLessThanOrEqual(500);
    expect(images.cls).toBeLessThan(0.1);
  });
});
