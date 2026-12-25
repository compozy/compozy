/** How browsers and Vite word a dynamic import that did not load. */
const CHUNK_ERROR_PREFIXES = [
  "Failed to fetch dynamically imported module",
  "error loading dynamically imported module",
  "Importing a module script failed",
  "Unable to preload CSS for ",
];

const RELOADED_BUILD_KEY = "compozy.reloaded-build.v1";
const BUILD_CHECK_TIMEOUT_MS = 3_000;

/**
 * Whether `error` is a part of the app that did not load. `React.lazy` keeps the failed import, so
 * only a page load can bring that part back.
 */
export function isChunkLoadError(error: unknown): boolean {
  return (
    error instanceof Error && CHUNK_ERROR_PREFIXES.some(prefix => error.message.startsWith(prefix))
  );
}

/** The entry script names the build: its file name changes with every part of the app. */
function entryScript(page: Document): string | null {
  return page.querySelector('script[type="module"][src]')?.getAttribute("src") ?? null;
}

async function servedEntryScript(): Promise<string | null> {
  const response = await fetch("/", {
    cache: "no-store",
    headers: { Accept: "text/html" },
    signal: AbortSignal.timeout(BUILD_CHECK_TIMEOUT_MS),
  });
  if (!response.ok) return null;
  return entryScript(new DOMParser().parseFromString(await response.text(), "text/html"));
}

/** Allows one reload for each served build, so a page that stays on its old build cannot loop. */
function claimReload(build: string): boolean {
  try {
    if (window.sessionStorage.getItem(RELOADED_BUILD_KEY) === build) return false;
    window.sessionStorage.setItem(RELOADED_BUILD_KEY, build);
    return true;
  } catch {
    // Without storage nothing limits the reloads.
    return false;
  }
}

/** An open dialog can hold text that is not saved. */
function isDialogOpen(): boolean {
  return document.querySelector('[role="dialog"], [role="alertdialog"]') !== null;
}

async function reloadForNewBuild(): Promise<void> {
  const loaded = entryScript(document);
  if (loaded === null) return;
  // A server that does not answer keeps the page: a reload would replace it with a browser error.
  const served = await servedEntryScript().catch(() => null);
  if (served === null || served === loaded) return;
  // A dialog can open while the server answers.
  if (isDialogOpen() || !claimReload(served)) return;
  window.location.reload();
}

/**
 * Reloads the page when a part of the app does not load because the server has a newer build. The
 * old files are gone then, and every part that is not loaded yet fails the same way. An open dialog
 * stops the reload. A dialog that failed to load offers one in its error boundary instead.
 */
export function installChunkReloadGuard(): () => void {
  let checking = false;
  const onPreloadError = () => {
    if (checking || isDialogOpen()) return;
    checking = true;
    void reloadForNewBuild().finally(() => {
      checking = false;
    });
  };
  window.addEventListener("vite:preloadError", onPreloadError);
  return () => window.removeEventListener("vite:preloadError", onPreloadError);
}
