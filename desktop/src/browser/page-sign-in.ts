import type { WebContents } from "electron";

/** Time for the operator to answer. The page then shows the answer of the site without a sign-in. */
export const signInLimit = 5 * 60_000;

export interface SignInRequest {
  url: string;
  realm: string;
  proxy: boolean;
}

export interface SignInAnswer {
  accept?: boolean;
  username?: string;
  password?: string;
}

/** The address that the server gets. */
const requested = (url: string) => url.split("#", 1)[0];

/**
 * Asks CompozyOS for the credentials of an HTTP sign-in. No error or log contains them. A failed
 * request, for example after the page closed, cancels the sign-in.
 *
 * `unneeded` aborts when the navigation that needs the sign-in ends, for example after **Stop**. The
 * daemon sees a new document itself, and it then cancels the sign-ins of the earlier one.
 */
export function ownSignIn(
  contents: WebContents,
  ask: (request: SignInRequest, unneeded: AbortSignal | undefined) => Promise<SignInAnswer>
): void {
  /** The navigation of the main frame that has no document yet. */
  let navigation: { url: string | undefined; end: AbortController } | undefined;
  const end = () => {
    navigation?.end.abort();
    navigation = undefined;
  };
  contents.on("did-start-navigation", ({ url, isMainFrame, isSameDocument }) => {
    if (!isMainFrame || isSameDocument) return;
    end();
    navigation = { url: requested(url), end: new AbortController() };
  });
  contents.on("did-redirect-navigation", ({ url, isMainFrame }) => {
    if (isMainFrame && navigation) navigation.url = requested(url);
  });
  contents.on("did-navigate", end);
  contents.on("did-stop-loading", end);
  contents.on("login", (event, { url }, { host, port, realm, isProxy }, answer) => {
    event.preventDefault();
    // The title of the prompt names the host that gets the credentials.
    const request = { url: isProxy ? `http://${host}:${port}` : url, realm, proxy: isProxy };
    const waits = navigation?.url === requested(url);
    void ask(request, waits ? navigation?.end.signal : undefined).then(
      ({ accept, username, password }) => {
        if (accept === true) answer(username ?? "", password ?? "");
        else answer();
      },
      () => answer()
    );
  });
}
