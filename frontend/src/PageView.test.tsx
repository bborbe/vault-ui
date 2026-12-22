import { render, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import PageView from "./PageView";
import type { PageResponse } from "./types";

// A hold reason long enough to have been clipped by the card pill's ellipsis —
// the measured 2026-12-01 case from the Development Pipeline Throughput page.
const LONG_REASON =
  "flag-provenance-unrecorded: no actor recorded; clear it with vault-cli task set " +
  "'Development Pipeline Throughput' flag true --by operator";

function pageWithHold(hold: PageResponse["hold"]): PageResponse {
  return {
    title: "Development Pipeline Throughput",
    body: "<p>body</p>",
    obsidian_url: "obsidian://open?vault=private-personal&file=23%20Topics%2FDevelopment%20Pipeline%20Throughput",
    backlinks: [],
    hold,
  };
}

function mockPage(body: PageResponse) {
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => body }),
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("PageView hold banner", () => {
  it("renders the hold reason with both the callout and pill classes so the page variant can override the pill", async () => {
    mockPage(
      pageWithHold({
        reason: "flag-provenance-unrecorded",
        label: "held",
        summary: LONG_REASON,
      } as PageResponse["hold"]),
    );

    const { container } = render(<PageView vault="private-personal" path="23 Topics/Development Pipeline Throughput.md" />);

    await waitFor(() => expect(container.querySelector(".page-hold")).not.toBeNull());

    const banner = container.querySelector(".page-hold")!;
    // The page variant must compose with .hold-reason — the callout styling in
    // styles.css is scoped to `.page-hold` and relies on both classes being set.
    expect(banner.classList.contains("hold-reason")).toBe(true);
    // data-reason is what styles.css and any future selector key off.
    expect(banner.getAttribute("data-reason")).toBe("flag-provenance-unrecorded");
    // The full reason text must reach the DOM — truncation is a CSS concern, but
    // a summary dropped in rendering would be invisible and untestable downstream.
    expect(banner.textContent).toContain("flag-provenance-unrecorded: no actor recorded");
    expect(banner.textContent).toContain("--by operator");
  });

  it("renders no banner when the wrapper holds nothing", async () => {
    mockPage(pageWithHold(undefined));

    const { container } = render(<PageView vault="private-personal" path="23 Topics/Development Pipeline Throughput.md" />);

    await waitFor(() => expect(container.querySelector(".page-view")).not.toBeNull());
    expect(container.querySelector(".page-hold")).toBeNull();
  });

  it("links a hold reason's PR only when the URL is http(s)", async () => {
    mockPage(
      pageWithHold({
        reason: "parked-on-pr",
        label: "held",
        summary: "waiting on review",
        pr_url: "https://github.com/bborbe/vault-ui/pull/1",
      } as PageResponse["hold"]),
    );

    const { container } = render(<PageView vault="private-personal" path="x.md" />);

    await waitFor(() => expect(container.querySelector(".hold-reason-pr")).not.toBeNull());
    expect(container.querySelector(".hold-reason-pr")!.getAttribute("href")).toBe(
      "https://github.com/bborbe/vault-ui/pull/1",
    );
  });
});

describe("PageView hand-off and backlinks", () => {
  it("renders the Obsidian hand-off and backlinks from the page response", async () => {
    mockPage({
      title: "Alpha",
      body: "<p>Alpha body</p>",
      obsidian_url: "obsidian://open?vault=private-personal&file=Alpha.md",
      backlinks: [{ name: "Links", url: "/v/private-personal/page/Links.md" }],
    });

    const { container } = render(
      <PageView vault="private-personal" path="Alpha.md" />,
    );

    await waitFor(() => expect(container.querySelector(".page-view")).not.toBeNull());
    expect(container.querySelector(".obsidian-link")!.getAttribute("href")).toBe(
      "obsidian://open?vault=private-personal&file=Alpha.md",
    );

    const backlinks = container.querySelector(".backlinks")!;
    const link = Array.from(backlinks.querySelectorAll("a")).find(
      (anchor) => anchor.textContent === "Links",
    );
    expect(link).toBeDefined();
    expect(link!.getAttribute("href")).toBe("/v/private-personal/page/Links.md");
  });
});
