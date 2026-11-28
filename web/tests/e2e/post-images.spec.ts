import path from "node:path";
import { expect, test, type Page } from "@playwright/test";

// End-to-end image post against a real backend. The create flow runs through
// a Server Action that calls the BFF on the server, which page.route cannot
// intercept, so this spec needs the API running with the post-images flag
// enabled for the test account:
//
//   E2E_BACKEND=1 E2E_EMAIL=... E2E_PASSWORD=... npx playwright test tests/e2e/post-images.spec.ts
const enabled = process.env.E2E_BACKEND === "1";
const fixture = (name: string) => path.join(__dirname, "fixtures", name);

test.describe("Post images", () => {
  test.skip(!enabled, "Set E2E_BACKEND=1 (with E2E_EMAIL and E2E_PASSWORD) to run against a live backend");

  async function login(page: Page) {
    await page.goto("/login");
    await page.getByLabel("Email address").fill(process.env.E2E_EMAIL ?? "");
    await page.locator("#password").fill(process.env.E2E_PASSWORD ?? "");
    await Promise.all([page.waitForURL((url) => !url.pathname.startsWith("/login")), page.getByRole("button", { name: "Sign in" }).click()]);
  }

  test("creates an image post, shows it in order, and opens it full size", async ({ page }) => {
    await login(page);
    await page.goto("/posts/create");
    const title = `Harbour ${Date.now()}`;
    await page.getByLabel("Title").fill(title);

    // A renamed text file is rejected and the typed title survives.
    await page.locator('input[type="file"]').setInputFiles(fixture("not-an-image.jpg"));
    await expect(page.getByRole("alert")).toContainText("isn't a JPEG, PNG, or WebP image");
    await expect(page.getByLabel("Title")).toHaveValue(title);

    await page.locator('input[type="file"]').setInputFiles([fixture("plain.png"), fixture("gps-orientation6.jpg")]);
    await expect(page.getByRole("button", { name: "Remove image 2" })).toBeVisible();
    await page.getByLabel("Alt text for image 1 (optional)").fill("A plain test pattern");
    await page.getByLabel("Alt text for image 2 (optional)").fill("Boats at dusk");

    // Reorder with the keyboard: the photo becomes first.
    await page.getByRole("button", { name: "Move image 2 earlier" }).focus();
    await page.keyboard.press("Enter");
    await expect(page.getByLabel("Alt text for image 1 (optional)")).toHaveValue("Boats at dusk");

    await expect(page.getByRole("button", { name: "Publish post" })).toBeEnabled();
    await page.getByRole("button", { name: "Publish post" }).click();
    await page.waitForURL("**/posts");

    await page.getByRole("link", { name: title }).first().click();
    await page.waitForURL(/\/posts\/\d+$/);
    const images = page.locator("article").getByRole("button", { name: /Open image \d of 2 full size/ });
    await expect(images).toHaveCount(2);
    await expect(images.nth(0).locator("img")).toHaveAttribute("alt", "Boats at dusk");
    await expect(images.nth(1).locator("img")).toHaveAttribute("alt", "A plain test pattern");

    await images.nth(0).focus();
    await page.keyboard.press("Enter");
    const dialog = page.getByRole("dialog");
    await expect(dialog).toContainText("Image 1 of 2");
    await page.keyboard.press("ArrowRight");
    await expect(dialog).toContainText("Image 2 of 2");
    await page.keyboard.press("Escape");
    await expect(dialog).toHaveCount(0);
    await expect(images.nth(0)).toBeFocused();
  });
});
