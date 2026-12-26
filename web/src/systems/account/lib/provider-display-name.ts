import type { SignInProvider } from "@/systems/account/lib/sign-in-contract";

const PROVIDER_LABEL: Record<SignInProvider, string> = {
  google: "Google",
  github: "GitHub",
};

export function providerDisplayName(provider: SignInProvider): string {
  return PROVIDER_LABEL[provider];
}
