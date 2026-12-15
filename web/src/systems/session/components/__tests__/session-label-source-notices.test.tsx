// Suite: Shared label-catalog source health model & notices (_dx.md:104, _uiux.md §H)
// Invariant: Loading, retryable catalog failures, access denials (forbidden), unsupported daemons,
//            and offline sources stay distinct under active label constraints; Retry triggers the
//            exact failed `(computer, profile)` refetch (never a no-op), keeps healthy sibling
//            profiles untouched, and clears on recovery; partial counts name every non-ok source.
// Owning layer: component (systems/session/components/session-labels)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { sessionKeys } from "../../lib/query-keys";
import {
  summarizeLabelSourceHealth,
  type LabelSourcesWithRetry,
} from "../../lib/session-label-source-health";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { SessionLabelSourceNotices } from "../session-labels/session-label-source-notices";

const PRIORITY_REF = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" };

function makeSourcesModel(
  sources: SessionLabelSourceCatalog[],
  retrySource?: (sourceKey: string) => void
): LabelSourcesWithRetry {
  const facets = buildSharedLabelFacets(sources);
  const bySourceKey = new Map(
    sources.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
  );
  const base: SessionLabelSourcesModel = {
    sources,
    facets,
    bySourceKey,
    isLoading: sources.some(src => src.status === "loading"),
    hasAnySupportedSource: sources.some(src => src.status === "ok" || src.status === "offline"),
    allUnsupported: sources.length > 0 && sources.every(src => src.status === "unsupported"),
    confirmedGroupInvalidation: () => ({ invalid: false }),
  };
  return { ...base, retrySource };
}

function makeCatalog(
  overrides: Partial<SessionLabelSourceCatalog> &
    Pick<SessionLabelSourceCatalog, "computerId" | "computerName">
): SessionLabelSourceCatalog {
  return {
    profileId: "default",
    profileName: "default",
    revision: "c1",
    groups: [],
    labels: [],
    status: "ok",
    canManage: true,
    ...overrides,
  };
}

describe("SessionLabelSourceNotices & summarizeLabelSourceHealth", () => {
  it("Should render nothing when no label filter, sort, group or board column constraint is active", () => {
    const model = makeSourcesModel([
      makeCatalog({ computerId: LOCAL_COMPUTER_ID, computerName: "This computer", status: "ok" }),
      makeCatalog({
        computerId: "cmp_peer",
        computerName: "omarchy",
        status: "error",
        revision: "",
        error: "503 Service Unavailable",
      }),
    ]);

    const health = summarizeLabelSourceHealth({
      labelSources: model,
      labelView: DEFAULT_SESSION_LABEL_VIEW_STATE,
      mode: "list",
    });
    expect(health.active).toBe(false);

    const { container } = render(
      <SessionLabelSourceNotices health={health} testIdPrefix="session-sidebar" />
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("Should retry only the exact failed computer/profile while keeping a healthy sibling profile out of errors and clearing on recovery", async () => {
    const user = userEvent.setup();
    const retrySource = vi.fn();

    const okLocal = makeCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      status: "ok",
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
    });
    const okPeerDefault = makeCatalog({
      computerId: "cmp_peer",
      computerName: "omarchy",
      profileId: "default",
      profileName: "default",
      status: "ok",
      revision: "c2",
    });
    const failedPeerWork = makeCatalog({
      computerId: "cmp_peer",
      computerName: "omarchy",
      profileId: "work",
      profileName: "work",
      status: "error",
      revision: "",
      error: "503 Service Unavailable",
      canManage: false,
    });

    const sortView = { ...DEFAULT_SESSION_LABEL_VIEW_STATE, sortGroup: PRIORITY_REF };
    const failedHealth = summarizeLabelSourceHealth({
      labelSources: makeSourcesModel([okLocal, okPeerDefault, failedPeerWork], retrySource),
      labelView: sortView,
      mode: "list",
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const refetchSpy = vi.spyOn(client, "refetchQueries").mockResolvedValue();

    const { rerender } = render(
      <QueryClientProvider client={client}>
        <SessionLabelSourceNotices health={failedHealth} testIdPrefix="session-sidebar" />
      </QueryClientProvider>
    );

    const failedBox = screen.getByTestId("session-sidebar-label-source-failed-cmp_peer-work");
    expect(failedBox).toHaveTextContent(/omarchy · work/i);
    expect(
      screen.queryByTestId("session-sidebar-label-source-failed-cmp_peer-default")
    ).not.toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-label-sources-uncounted")).toHaveTextContent(
      "Partial counts · Not counted: omarchy · work"
    );

    await user.click(within(failedBox).getByRole("button", { name: "Retry" }));
    expect(retrySource).toHaveBeenCalledTimes(1);
    expect(retrySource).toHaveBeenCalledWith(sourceCatalogKey("cmp_peer", "work"));
    // Source model retrySource is the single owner when provided; QueryClient fallback is not called.
    expect(refetchSpy).not.toHaveBeenCalled();

    // After catalog refetch recovers, notice and uncounted banner disappear.
    const recoveredPeerWork = makeCatalog({
      computerId: "cmp_peer",
      computerName: "omarchy",
      profileId: "work",
      profileName: "work",
      status: "ok",
      revision: "c3",
    });
    const recoveredHealth = summarizeLabelSourceHealth({
      labelSources: makeSourcesModel([okLocal, okPeerDefault, recoveredPeerWork], retrySource),
      labelView: sortView,
      mode: "list",
    });
    rerender(
      <QueryClientProvider client={client}>
        <SessionLabelSourceNotices health={recoveredHealth} testIdPrefix="session-sidebar" />
      </QueryClientProvider>
    );
    expect(screen.queryByTestId("session-sidebar-label-source-notices")).not.toBeInTheDocument();
  });

  it("Should never render a no-op Retry button when no retry handler or QueryClient exists, and should refetch via QueryClient fallback when mounted in a provider", async () => {
    const user = userEvent.setup();
    const failedModel = makeSourcesModel([
      makeCatalog({
        computerId: "cmp_peer",
        computerName: "omarchy",
        profileId: "work",
        profileName: "work",
        status: "error",
        revision: "",
      }),
    ]);
    const health = summarizeLabelSourceHealth({
      labelSources: failedModel,
      labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: PRIORITY_REF },
      mode: "list",
    });

    // Without retrySource AND without QueryClient: static warning note, zero no-op Retry button.
    const { unmount } = render(
      <SessionLabelSourceNotices health={health} testIdPrefix="session-sidebar" />
    );
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    expect(
      screen.getByTestId("session-sidebar-label-source-failed-cmp_peer-work")
    ).toHaveTextContent(/Couldn’t load labels from omarchy/i);
    unmount();

    // With QueryClient fallback: Retry refetches ONLY the exact (computer, profile, active) query key.
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const refetchSpy = vi.spyOn(client, "refetchQueries").mockResolvedValue();
    const { unmount: unmountNamed } = render(
      <QueryClientProvider client={client}>
        <SessionLabelSourceNotices health={health} testIdPrefix="session-sidebar" />
      </QueryClientProvider>
    );
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(refetchSpy).toHaveBeenCalledWith({
      queryKey: sessionKeys.forComputer("cmp_peer").labelCatalog("work", false),
      exact: true,
    });
    unmountNamed();

    // Empty profileId must stay scoped to `labelCatalog("", false)` with exact: true (never all profiles).
    refetchSpy.mockClear();
    const emptyProfileHealth = summarizeLabelSourceHealth({
      labelSources: makeSourcesModel([
        makeCatalog({
          computerId: "cmp_peer",
          computerName: "omarchy",
          profileId: "",
          profileName: "default",
          status: "error",
          revision: "",
        }),
      ]),
      labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: PRIORITY_REF },
      mode: "list",
    });
    render(
      <QueryClientProvider client={client}>
        <SessionLabelSourceNotices health={emptyProfileHealth} testIdPrefix="session-sidebar" />
      </QueryClientProvider>
    );
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(refetchSpy).toHaveBeenCalledWith({
      queryKey: sessionKeys.forComputer("cmp_peer").labelCatalog("", false),
      exact: true,
    });
  });

  it("Should avoid duplicating sources already covered by computer-level footer notices or totals", () => {
    const model = makeSourcesModel([
      makeCatalog({
        computerId: "cmp_off",
        computerName: "offline-box",
        status: "offline",
        revision: "c1",
      }),
      makeCatalog({
        computerId: "cmp_fail",
        computerName: "failed-box",
        status: "error",
        revision: "",
      }),
      makeCatalog({
        computerId: "cmp_cat_err",
        computerName: "catalog-err-box",
        status: "error",
        revision: "",
      }),
    ]);
    const health = summarizeLabelSourceHealth({
      labelSources: model,
      labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: PRIORITY_REF },
      mode: "list",
    });
    render(
      <SessionLabelSourceNotices
        excludeFailedComputerIds={new Set(["cmp_fail"])}
        excludeUncountedNames={new Set(["offline-box", "failed-box"])}
        health={health}
        testIdPrefix="session-sidebar"
      />
    );
    expect(
      screen.queryByTestId("session-sidebar-label-source-failed-cmp_fail-default")
    ).not.toBeInTheDocument();
    expect(
      screen.getByTestId("session-sidebar-label-source-failed-cmp_cat_err-default")
    ).toBeInTheDocument();
    expect(screen.getByTestId("session-sidebar-label-sources-uncounted")).toHaveTextContent(
      "Partial counts · Not counted: catalog-err-box"
    );
  });

  it("Should keep loading, denied (forbidden), unsupported, and offline states distinct", () => {
    const model = makeSourcesModel([
      makeCatalog({ computerId: LOCAL_COMPUTER_ID, computerName: "This computer", status: "ok" }),
      makeCatalog({
        computerId: "cmp_loading",
        computerName: "build-box",
        status: "loading",
        revision: "",
      }),
      makeCatalog({
        computerId: "cmp_denied",
        computerName: "locked-box",
        status: "forbidden",
        revision: "",
        canManage: false,
      }),
      makeCatalog({
        computerId: "cmp_old",
        computerName: "legacy-box",
        status: "unsupported",
        revision: "",
        canManage: false,
      }),
      makeCatalog({
        computerId: "cmp_off",
        computerName: "offline-box",
        status: "offline",
        revision: "c4",
        canManage: false,
      }),
    ]);

    const groupView = { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: PRIORITY_REF };
    const health = summarizeLabelSourceHealth({
      labelSources: model,
      labelView: groupView,
      mode: "list",
    });

    expect(health.loading).toHaveLength(1);
    expect(health.forbidden).toHaveLength(1);
    expect(health.unsupported).toHaveLength(1);
    expect(health.offline).toHaveLength(1);
    expect(health.offline[0]?.hasCachedCatalog).toBe(true);
    expect(health.uncountedNames).toEqual(["build-box", "locked-box", "legacy-box", "offline-box"]);

    render(<SessionLabelSourceNotices health={health} testIdPrefix="session-sidebar" />);
    expect(
      screen.getByTestId("session-sidebar-label-source-loading-cmp_loading-default")
    ).toBeInTheDocument();
    expect(
      screen.getByTestId("session-sidebar-label-source-forbidden-cmp_denied-default")
    ).toHaveTextContent(/Label access on locked-box was denied/i);
    expect(
      screen.getByTestId("session-sidebar-label-source-unsupported-cmp_old-default")
    ).toHaveTextContent(/Update CompozyOS on legacy-box/i);
    expect(screen.getByTestId("session-sidebar-label-sources-uncounted")).toHaveTextContent(
      "Not counted: build-box, locked-box, legacy-box, offline-box"
    );
  });

  it("Should scope health summary to one computerId when provided (Separate/Scoped/Single)", () => {
    const model = makeSourcesModel([
      makeCatalog({ computerId: LOCAL_COMPUTER_ID, computerName: "This computer", status: "ok" }),
      makeCatalog({
        computerId: "cmp_peer",
        computerName: "omarchy",
        status: "error",
        revision: "",
      }),
    ]);

    const localHealth = summarizeLabelSourceHealth({
      labelSources: model,
      labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: PRIORITY_REF },
      mode: "board",
      computerId: LOCAL_COMPUTER_ID,
    });
    expect(localHealth.hasIssues).toBe(false);
    expect(localHealth.uncountedNames).toEqual([]);

    const peerHealth = summarizeLabelSourceHealth({
      labelSources: model,
      labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: PRIORITY_REF },
      mode: "board",
      computerId: "cmp_peer",
    });
    expect(peerHealth.hasIssues).toBe(true);
    expect(peerHealth.failed).toHaveLength(1);
    expect(peerHealth.uncountedNames).toEqual(["omarchy"]);
  });
});
