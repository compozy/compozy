import type { PasswordRequest } from "./credential-store";

/** The prefix of the ID of a password request. The other requests use another API. */
const PASSWORD_REQUEST_ID = /^crq_/;

/** Tells whether the ID of a notification is the one of a password request. */
export function isPasswordRequestId(requestId: string): boolean {
  return PASSWORD_REQUEST_ID.test(requestId);
}

/** The session screen (M5) of a request. */
export function passwordSessionRoute({ computerId, request, subject }: PasswordRequest) {
  const title = subject?.session.name;
  return {
    pathname: "/session",
    params: {
      computer: computerId,
      workspace: request.workspace_id,
      session: request.session_id,
      ...(title && { title }),
    },
  } as const;
}

/** The setup of this phone. Open it with the anchor, so Back goes to the settings. */
export const PASSWORD_APPROVALS_ROUTE = "/settings/password-approvals";
