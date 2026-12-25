import { PHASE_PRODUCTION_BUILD } from "next/constants";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { loadChangelogReleases } from "../changelog/github-client";
import type { ChangelogRelease, ChangelogReleasesResult } from "../changelog/types";
import { getCurrentRelease, selectCurrentReleaseTag } from "../release/current-release";
import { FALLBACK_RELEASE_TAG } from "../release/release-fallback";
import { countPublishedReleases } from "../release/release-count";
import { readStarCount } from "../release/star-count";

vi.mock("../changelog/github-client", () => ({
  loadChangelogReleases: vi.fn(),
}));

const RELEASES = "https://github.com/compozy/compozy/releases/tag";

function release(version: string): ChangelogRelease {
  const prerelease = version.includes("-");
  return {
    version,
    name: null,
    body: "",
    summary: `Published release notes for ${version}.`,
    publishedAt: "2026-08-01T00:00:00Z",
    channel: prerelease ? "beta" : "stable",
    prerelease,
    url: `${RELEASES}/${version}`,
    sourceArchiveUrl: "https://example.invalid/tarball",
    sourceZipUrl: "https://example.invalid/zipball",
    assets: [],
    headings: [],
    pullRequestNumbers: [],
  };
}

function ready(versions: string[]): ChangelogReleasesResult {
  return { status: "ready", releases: versions.map(release) };
}

describe("current release resolution", () => {
  beforeEach(() => {
    vi.mocked(loadChangelogReleases).mockReset();
  });

  it("selects the highest semver tag regardless of list order", () => {
    const releases = ["v0.3.0-beta.3", "v0.3.0-beta.5", "v0.3.0-beta.4"].map(release);
    expect(selectCurrentReleaseTag(releases)).toBe("v0.3.0-beta.5");
  });

  it("orders prerelease identifiers numerically", () => {
    const releases = ["v0.3.0-beta.9", "v0.3.0-beta.10"].map(release);
    expect(selectCurrentReleaseTag(releases)).toBe("v0.3.0-beta.10");
  });

  it("prefers a stable release over every prerelease of the same version", () => {
    const releases = ["v0.3.0-beta.9", "v0.3.0", "v0.3.0-beta.10"].map(release);
    expect(selectCurrentReleaseTag(releases)).toBe("v0.3.0");
  });

  it("ignores a prerelease with a higher version while a stable release exists", () => {
    const releases = ["v0.9.0-beta.1", "v0.8.9", "v0.8.17"].map(release);
    expect(selectCurrentReleaseTag(releases)).toBe("v0.8.17");
  });

  it("skips tags that do not parse as semver", () => {
    const releases = ["nightly-2026-08-01", "v0.3.0-beta.2"].map(release);
    expect(selectCurrentReleaseTag(releases)).toBe("v0.3.0-beta.2");
  });

  it("returns null when no release carries a valid tag", () => {
    expect(selectCurrentReleaseTag([])).toBeNull();
    expect(selectCurrentReleaseTag([release("not-a-tag")])).toBeNull();
  });

  it("resolves the latest published release from GitHub", async () => {
    vi.mocked(loadChangelogReleases).mockResolvedValue(
      ready(["v0.3.0-beta.4", "v0.3.0-beta.5", "v0.3.0-beta.1"])
    );

    await expect(getCurrentRelease()).resolves.toEqual({
      tag: "v0.3.0-beta.5",
      source: "github",
    });
  });

  describe("without a usable release list", () => {
    const lists: Array<[string, ChangelogReleasesResult]> = [
      [
        "unavailable",
        { status: "unavailable", error: { kind: "network", message: "GitHub returned 403" } },
      ],
      ["without version tags", ready(["nightly-2026-08-01"])],
    ];
    const redirectTo = (tag: string) =>
      vi.fn<typeof fetch>(
        async () => new Response(null, { status: 302, headers: { location: `${RELEASES}/${tag}` } })
      );
    const noAnswer = () => vi.fn<typeof fetch>(async () => new Response(null, { status: 503 }));

    beforeEach(() => {
      vi.spyOn(console, "error").mockImplementation(() => {});
    });

    afterEach(() => {
      vi.unstubAllGlobals();
      vi.unstubAllEnvs();
      vi.restoreAllMocks();
    });

    it.each(lists)("reads the latest-release redirect when the list is %s", async (_, list) => {
      vi.mocked(loadChangelogReleases).mockResolvedValue(list);
      const fetchMock = redirectTo("v0.8.17");
      vi.stubGlobal("fetch", fetchMock);

      await expect(getCurrentRelease()).resolves.toEqual({ tag: "v0.8.17", source: "github" });
      expect(fetchMock).toHaveBeenCalledWith(
        "https://github.com/compozy/compozy/releases/latest",
        expect.objectContaining({ method: "HEAD", redirect: "manual" })
      );
    });

    it.each([
      ["GitHub does not answer", noAnswer()],
      ["the redirect names a prerelease", redirectTo("v0.9.0-beta.1")],
    ])("keeps the last good page on the deployed site when %s", async (_, fetchMock) => {
      vi.stubEnv("NODE_ENV", "production");
      vi.mocked(loadChangelogReleases).mockResolvedValue(lists[0]![1]);
      vi.stubGlobal("fetch", fetchMock);

      await expect(getCurrentRelease()).rejects.toThrow("release could not be read");
    });

    it("uses the version of the checkout in a build without GitHub", async () => {
      vi.stubEnv("NODE_ENV", "production");
      vi.stubEnv("NEXT_PHASE", PHASE_PRODUCTION_BUILD);
      vi.mocked(loadChangelogReleases).mockResolvedValue(lists[0]![1]);
      vi.stubGlobal("fetch", noAnswer());

      await expect(getCurrentRelease()).resolves.toEqual({
        tag: FALLBACK_RELEASE_TAG,
        source: "fallback",
      });
    });
  });

  it("keeps the version of the checkout renderable as an explicit pin", () => {
    expect(FALLBACK_RELEASE_TAG).toMatch(/^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/);
  });
});

/** A GitHub release payload as the REST list returns it. */
function payload(index: number, { draft = false } = {}) {
  const tag = `v0.${index}.0`;
  return {
    tag_name: tag,
    name: null,
    body: null,
    html_url: `https://github.com/compozy/compozy/releases/tag/${tag}`,
    published_at: draft ? null : "2026-08-01T00:00:00Z",
    prerelease: false,
    draft,
    tarball_url: "https://example.invalid/tarball",
    zipball_url: "https://example.invalid/zipball",
    assets: [],
  };
}

describe("published release count", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("counts every published release across pages, with no changelog cutoff", async () => {
    // 78 published releases (the oldest predate the changelog cutoff) plus one draft. GitHub can
    // return a short page mid-list, as it does for the live repository's second page.
    const all = [payload(0, { draft: true }), ...Array.from({ length: 78 }, (_, i) => payload(i))];
    const pages = [all.slice(0, 25), all.slice(25, 49), all.slice(49, 74), all.slice(74)];
    const fetchMock = vi.fn(async (url: string) => {
      const page = Number(new URL(url).searchParams.get("page"));
      const next = new URL(url);
      next.searchParams.set("page", String(page + 1));
      return Response.json(pages[page - 1], {
        headers: page < pages.length ? { link: `<${next}>; rel="next"` } : {},
      });
    });
    vi.stubGlobal("fetch", fetchMock);

    await expect(countPublishedReleases()).resolves.toBe(78);
    expect(fetchMock).toHaveBeenCalledTimes(4);
  });

  it("returns null instead of a partial count when GitHub fails", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) =>
        new URL(url).searchParams.get("page") === "1"
          ? Response.json(
              Array.from({ length: 25 }, (_, i) => payload(i)),
              {
                headers: {
                  link: '<https://api.github.com/repos/compozy/compozy/releases?page=2>; rel="next"',
                },
              }
            )
          : new Response("rate limited", { status: 403 })
      )
    );

    await expect(countPublishedReleases()).resolves.toBeNull();
  });
});

describe("star count", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
  });

  it("reads the stargazers of the repository", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) =>
        url === "https://api.github.com/repos/compozy/compozy"
          ? Response.json({ stargazers_count: 2860 })
          : new Response("not found", { status: 404 })
      )
    );
    await expect(readStarCount()).resolves.toBe(2860);
  });

  it("has no count when GitHub fails or when production has no token", async () => {
    const fetchMock = vi.fn(async () => new Response("rate limited", { status: 403 }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(readStarCount()).resolves.toBeNull();
    expect(fetchMock).toHaveBeenCalledTimes(1);

    vi.stubEnv("VERCEL_ENV", "production");
    vi.stubEnv("COMPOZY_SITE_GITHUB_TOKEN", "");
    await expect(readStarCount()).resolves.toBeNull();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
