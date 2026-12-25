export type SignInProvider = "google" | "github";

export type SignInReauthReason =
  | "device_revoked"
  | "account_deleted"
  | "session_invalid"
  | "computer_unlinked"
  | "token_revoked";

export type SignInNoticeKind =
  | "cancelled"
  | "timed_out"
  | "cloud_unreachable"
  | "reauth"
  | "account_deleting"
  | "token_revoked";

export interface SignInNoticeFixture {
  kind: SignInNoticeKind;
  message: string;
  retryable?: boolean;
}

export interface SignInWaitingAttemptFixture {
  attemptId: string;
  provider: SignInProvider;
  userCode: string;
  verificationUri: string;
  verificationUriComplete: string;
}

export interface SignInScreenPreset {
  title: string;
  subtitle?: string;
  notice?: SignInNoticeFixture;
  waiting?: SignInWaitingAttemptFixture;
  buttonsDisabled?: boolean;
  tokenRevoked?: boolean;
  cliHintCommand?: string;
  initialMarketingOptIn?: boolean;
}

export type CloudPageKind =
  | "activate"
  | "signed_in"
  | "email_unverified"
  | "code_used"
  | "unsubscribe";

export interface CloudPagePreset {
  kind: CloudPageKind;
  browserAddress: string;
  installationName: string;
  provider: SignInProvider;
  userCode: string;
  accountEmail: string;
  initialUnsubscribed?: boolean;
}

export const SIGN_IN_CLI_LOGIN_COMMAND = "compozy account login";
export const SIGN_IN_TERMS_URL = "https://compozy.com/legal/terms";
export const SIGN_IN_PRIVACY_URL = "https://compozy.com/legal/privacy";
export const SIGN_IN_REFUNDS_URL = "https://compozy.com/legal/refunds";
export const CLOUD_DOWNLOAD_URL = "https://compozy.com/download";
export const CLOUD_OPEN_APP_URL = "compozyos://open/";
export const CLOUD_SUPPORT_EMAIL = "support@compozy.com";
