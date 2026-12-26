import * as credentials from "@compozy/i18n/messages/mobile_credentials";
import * as m from "@compozy/i18n/messages/mobile_needs_you";
import { useLocale } from "@compozy/i18n/react";
import CircleSlash from "lucide-react-native/icons/circle-slash";
import CloudOff from "lucide-react-native/icons/cloud-off";

import { Button, EmptyState } from "@/components/ui";
import { RequestScroll, SkeletonCard } from "@/features/needs-you/needs-you-list";

import type { PasswordLookup } from "./credentials-context";
import { PasswordCard, type PasswordCardProps } from "./password-card";

/**
 * One password request by its ID, for a notification. The request can be old, so the screen also
 * says how it ended or that it is gone.
 */
export function PasswordScreen({
  lookup,
  onRetry,
  ...card
}: Omit<PasswordCardProps, "entry"> & { lookup: PasswordLookup; onRetry(): void }) {
  const locale = useLocale();
  return (
    <RequestScroll>
      {lookup.status === "loading" && <SkeletonCard />}
      {lookup.status === "found" && <PasswordCard {...card} entry={lookup.entry} />}
      {lookup.status === "gone" && (
        <EmptyState
          icon={CircleSlash}
          title={credentials.mobile_credentials_gone({}, { locale })}
          className="flex-1"
        />
      )}
      {lookup.status === "unreachable" && (
        <EmptyState
          icon={CloudOff}
          title={m.mobile_needs_you_request_load_failed({}, { locale })}
          description={m.mobile_needs_you_request_load_failed_text({}, { locale })}
          className="flex-1"
          actions={
            <Button
              label={m.mobile_needs_you_try_again({}, { locale })}
              variant="secondary"
              onPress={onRetry}
            />
          }
        />
      )}
    </RequestScroll>
  );
}
