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
/** The saved connection and what CompozyOS noticed about its token. */
export type CredentialSourceChange = OperationResponse<"putCredentialSource", 200>;
export type CredentialGrant = OperationResponse<"listCredentialGrants", 200>["grants"][number];
export type CredentialUsesPage = OperationResponse<"listCredentialUses", 200>;
export type CredentialUse = CredentialUsesPage["uses"][number];
export type CredentialRegistration = OperationRequestBody<"addCredentialApprover">;
export type CredentialProof = OperationRequestBody<"approveCredentialRequest">["proof"];

/** How the page makes its key. The desktop app and a browser never share one. */
export type ApprovalDeviceKind = "desktop" | "browser";
