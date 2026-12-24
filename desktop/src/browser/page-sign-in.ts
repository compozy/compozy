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

/**
 * Asks CompozyOS for the credentials of an HTTP sign-in. No error or log contains them. A failed
 * request, for example after the page closed, cancels the sign-in.
 */
export function ownSignIn(
  contents: WebContents,
  ask: (request: SignInRequest) => Promise<SignInAnswer>
): void {
  contents.on("login", (event, { url }, { host, port, realm, isProxy }, answer) => {
    event.preventDefault();
    // The title of the prompt names the host that gets the credentials.
    const request = { url: isProxy ? `http://${host}:${port}` : url, realm, proxy: isProxy };
    void ask(request).then(
      ({ accept, username, password }) => {
        if (accept === true) answer(username ?? "", password ?? "");
        else answer();
      },
      () => answer()
    );
  });
}
