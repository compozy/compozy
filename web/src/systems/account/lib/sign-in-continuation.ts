import type { QueryClient } from "@tanstack/react-query";

interface SignInContinuation {
  redirect: string;
  email: string;
  run: () => Promise<void>;
}

const continuations = new WeakMap<QueryClient, SignInContinuation>();

export function continueAfterSignIn(client: QueryClient, continuation: SignInContinuation) {
  continuations.set(client, continuation);
}

export async function resumeAfterSignIn(client: QueryClient, redirect: string, email?: string) {
  const continuation = continuations.get(client);
  continuations.delete(client);
  if (
    continuation &&
    continuation.redirect === redirect &&
    continuation.email === email?.toLowerCase()
  ) {
    await continuation.run();
  }
}
