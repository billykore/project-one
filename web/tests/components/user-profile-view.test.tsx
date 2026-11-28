import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("next/navigation", () => ({ useSearchParams: () => new URLSearchParams(), useRouter: () => ({ push: vi.fn(), refresh: vi.fn() }) }));
vi.mock("next/link", () => ({
  default: ({ children, ...props }: { children: React.ReactNode; [key: string]: unknown }) => React.createElement("a", props, children),
}));
vi.mock("next/image", () => ({
  default: (props: React.ImgHTMLAttributes<HTMLImageElement> & { loader?: unknown }) => {
    const rest: Record<string, unknown> = { ...props };
    delete rest.loader;
    return React.createElement("img", rest);
  },
}));
vi.mock("@/components/layout/navbar", () => ({ default: () => null }));
vi.mock("@/components/layout/site-footer", () => ({ default: () => null }));
vi.mock("@/hooks/use-profile-controller", () => ({
  useProfileController: () => ({
    isOwner: false, isFollowing: false, isFollowingPending: false, handleFollowToggle: vi.fn(),
    pwdForm: {}, errors: {}, isSubmittingPwd: false, pwdSuccess: false, handlePwdChange: vi.fn(), submitPasswordChange: vi.fn(),
    followers: [], following: [],
  }),
}));

const { default: UserProfileView } = await import("@/components/profile/user-profile-view");

let container: HTMLDivElement;
let root: Root;
beforeEach(() => {
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});
afterEach(() => act(() => root.unmount()));

const profile = { username: "author", name: "Ada Author", email: "a@example.test" };
const image = { id: "a", position: 1, width: 300, height: 200, alt_text: "Boats", urls: { thumb: "/media/images/a/thumb", display: "/media/images/a/display", full: "/media/images/a/full" } };

describe("UserProfileView post cards", () => {
  it("lets readers open a card's image full size without nesting it in the card link", () => {
    act(() =>
      root.render(
        <UserProfileView
          profile={profile as never}
          followers={[]}
          following={[]}
          posts={[
            { id: 1, title: "Harbour", content: "", created_at: "2026-11-01T00:00:00Z", images: [image] },
            { id: 2, title: "Text only", content: "Words", created_at: "2026-11-02T00:00:00Z" },
          ]}
        />,
      ),
    );

    const open = container.querySelector<HTMLButtonElement>('button[aria-label="Open image 1 of 1 full size"]')!;
    expect(open).not.toBeNull();
    expect(open.closest("a")).toBeNull();
    act(() => open.click());
    expect(document.body.querySelector('[role="dialog"]')!.textContent).toContain("Boats");

    const titles = Array.from(container.querySelectorAll("article h3 a")).map((a) => [a.textContent, a.getAttribute("href")]);
    expect(titles).toEqual([
      ["Harbour", "/posts/1"],
      ["Text only", "/posts/2"],
    ]);
    const textCard = container.querySelectorAll("article")[1];
    expect(textCard.querySelector("img, button")).toBeNull();
  });
});
