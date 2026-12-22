import { useRouter } from "expo-router";

import { usePaywallStore } from "@/features/billing/billing-context";
import { PaywallScreen } from "@/features/billing/paywall-screen";

export default function PaywallRoute() {
  const router = useRouter();
  const store = usePaywallStore();
  // The screen renders once more while it closes after a sign-out.
  if (!store) return null;
  return <PaywallScreen store={store} onAccount={() => router.push("/account")} />;
}
