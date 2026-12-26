import type { OperationRequestBody, OperationResponse } from "@compozy/client";

export type CredentialRequestsPage = OperationResponse<"listCredentialRequests", 200>;
export type CredentialRequest = CredentialRequestsPage["requests"][number];
export type CredentialSigningContext = OperationResponse<"getCredentialSigningContext", 200>;
export type CredentialSigningKey = CredentialSigningContext["this_device"][number];
export type CredentialApprover = OperationResponse<
  "listCredentialApprovers",
  200
>["approvers"][number];
export type CredentialSourceState = OperationResponse<"getCredentialSource", 200>;
export type CredentialSource = NonNullable<CredentialSourceState["source"]>;
export type CredentialRegistration = OperationRequestBody<"addCredentialApprover">;
export type CredentialProof = OperationRequestBody<"approveCredentialRequest">["proof"];

/** How the page makes its key. The desktop app and a browser never share one. */
export type ApprovalDeviceKind = "desktop" | "browser";
