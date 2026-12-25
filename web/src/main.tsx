import { RouterProvider, createRouter } from "@tanstack/react-router";
import { StrictMode } from "react";
import ReactDOM from "react-dom/client";

import { getLocale, installLocaleRuntime, subscribeLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/runtime_language";
import { TooltipProvider, UIProvider } from "@compozy/ui";

import { installChunkReloadGuard } from "@/lib/chunk-reload-guard";
import { installFileDropGuard } from "@/lib/file-drop-guard";
import { installPageTranslationGuard } from "@/lib/page-translation-guard";
import { restoreScrollOutsideShell } from "@/lib/router-scroll-restoration";
import { installDesktopRoutes } from "@/systems/os";
import { ThemeToaster, installThemeRuntime } from "@/systems/theme";
import type { TopbarRouteContext } from "@/types/topbar";
import { routeTree } from "./routeTree.gen";

import { getContext } from "./integrations/tanstack-query/root-context";
import { Provider as TanStackQueryProvider } from "./integrations/tanstack-query/root-provider";

import "./app.css";

const TanStackQueryProviderContext = getContext();
// No `defaultViewTransition`: the router cannot tell an in-window drill from a
// window focus change, and its callback resolves before React commits. The OS
// window-manager runtime owns view transitions (`runViewTransition`).
const router = createRouter({
  routeTree,
  context: {
    ...TanStackQueryProviderContext,
  },
  defaultPreload: "intent",
  defaultStructuralSharing: true,
  defaultPreloadStaleTime: 0,
});
// Not a `createRouter` option: there it would track scroll on shell routes, which never restore.
restoreScrollOutsideShell(router);

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }

  interface RouteContext {
    /**
     * Static topbar metadata declared by every TanStack Router route's
     * `beforeLoad`. The shell resolves the deepest label into the Topbar H1
     * and earlier labels into breadcrumb ancestry.
     */
    topbar?: TopbarRouteContext;
  }
}

// Keeps <html> painted with the resolved theme (the boot script set it pre-paint).
installThemeRuntime();
const disposeChunkReloadGuard = installChunkReloadGuard();
const disposePageTranslationGuard = installPageTranslationGuard();
const disposeFileDropGuard = installFileDropGuard();
const disposeDesktopRoutes = installDesktopRoutes(router.history);
const disposeLocale = installLocaleRuntime(window.compozyShell?.locale);
function updateDescription() {
  document
    .getElementById("app-description")
    ?.setAttribute("content", m.runtime_language_description({}, { locale: getLocale() }));
}
updateDescription();
const disposeDescription = subscribeLocale(updateDescription);
if (import.meta.hot)
  import.meta.hot.dispose(() => {
    disposeDescription();
    disposeLocale();
    disposeDesktopRoutes();
    disposeFileDropGuard();
    disposePageTranslationGuard();
    disposeChunkReloadGuard();
  });

const rootElement = document.getElementById("app");
if (rootElement && !rootElement.innerHTML) {
  const root = ReactDOM.createRoot(rootElement);
  root.render(
    <StrictMode>
      <UIProvider reducedMotion="user">
        <TooltipProvider>
          <TanStackQueryProvider {...TanStackQueryProviderContext}>
            <RouterProvider router={router} />
          </TanStackQueryProvider>
          {/* Top-right, 8px clear of the menubar: the shell's floating-chrome
              region, and the one corner the dock never occupies. Below 600px
              Sonner reads its own offset, and the toast takes the full width. */}
          <ThemeToaster
            position="top-right"
            visibleToasts={3}
            offset={{ top: "calc(var(--height-menubar) + 0.5rem)", right: "0.75rem" }}
            mobileOffset={{
              top: "calc(var(--height-menubar) + 0.5rem)",
              left: "0.5rem",
              right: "0.5rem",
            }}
          />
        </TooltipProvider>
      </UIProvider>
    </StrictMode>
  );
}
