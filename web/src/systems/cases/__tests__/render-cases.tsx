/** Mounts the case screens under a real router, a query client and the window head. */
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
  useNavigate,
  useParams,
  useSearch,
} from "@tanstack/react-router";
import { act, type ReactNode } from "react";

import { TooltipProvider, Topbar, TopbarSlotProvider, useTopbarSlotValue } from "@compozy/ui";

import { WindowScopeContext } from "@/hooks/use-window-scope";

import { CaseDetailPage } from "../components/case-detail-page";
import { CasesPage } from "../components/cases-page";
import { QuietPage } from "../components/quiet-page";
import { validateCaseDetailSearch, validateCaseListSearch } from "../lib/case-search";
import { validateQuietSearch } from "../lib/quiet-search";

function Toolbar() {
  const slot = useTopbarSlotValue();
  return slot?.toolbar ? <div data-testid="window-toolbar">{slot.toolbar}</div> : null;
}

// The app registers its own route tree, so these routes read their address without its types.
function useAddressSearch(): Record<string, unknown> {
  const search: object = useSearch({ strict: false, structuralSharing: false });
  return Object.fromEntries(Object.entries(search));
}

function ListRoute() {
  const search = validateCaseListSearch(useAddressSearch());
  return <CasesPage onBack={() => undefined} search={search} />;
}

function DetailRoute() {
  const { id = "" } = useParams({ strict: false }) as { id?: string };
  const search = validateCaseDetailSearch(useAddressSearch());
  const navigate = useNavigate();
  return (
    <CaseDetailPage
      id={id}
      onBack={list => void navigate({ to: "/cases", search: list })}
      search={search}
    />
  );
}

function QuietRoute() {
  const search = validateQuietSearch(useAddressSearch());
  return <QuietPage onBack={() => undefined} search={search} />;
}

export function testQueryClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

let windows = 0;

/** `ui` renders at `/`; the case routes render their pages. */
export async function renderCases(
  path: string,
  { client = testQueryClient(), ui = null }: { client?: QueryClient; ui?: ReactNode } = {}
) {
  // Each render stands for a new window.
  windows += 1;
  const windowId = `window-${windows}`;
  const root = createRootRoute({
    component: () => (
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <TopbarSlotProvider>
            <Topbar title="Test" />
            <Toolbar />
            <WindowScopeContext value={windowId}>
              <Outlet />
            </WindowScopeContext>
          </TopbarSlotProvider>
        </TooltipProvider>
      </QueryClientProvider>
    ),
  });
  const home = createRoute({ getParentRoute: () => root, path: "/", component: () => ui });
  const list = createRoute({
    getParentRoute: () => root,
    path: "/cases",
    validateSearch: validateCaseListSearch,
    component: ListRoute,
  });
  const detail = createRoute({
    getParentRoute: () => root,
    path: "/cases/$id",
    validateSearch: validateCaseDetailSearch,
    component: DetailRoute,
  });
  const quiet = createRoute({
    getParentRoute: () => root,
    path: "/quiet-heartbeats",
    validateSearch: validateQuietSearch,
    component: QuietRoute,
  });
  const session = createRoute({
    getParentRoute: () => root,
    path: "/session/$id",
    component: () => <p>Session window</p>,
  });
  const router = createRouter({
    routeTree: root.addChildren([home, list, detail, quiet, session]),
    history: createMemoryHistory({ initialEntries: [path] }),
  });
  const result = render(<RouterProvider router={router} />);
  await act(() => router.load());
  return { ...result, router, client };
}
