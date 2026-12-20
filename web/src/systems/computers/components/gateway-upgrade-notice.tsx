import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Info } from "@compozy/ui/icons";
import { Alert, AlertDescription, AlertTitle, Button, buttonVariants, toast } from "@compozy/ui";

import { dismissMigrationNotice } from "../adapters/migration-notices-api";
import { migrationNoticesOptions } from "../lib/query-options";

const launchPost = "https://compozy.com/blog/compozy-0-8-remote-computers";

export function GatewayUpgradeNotice() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const options = migrationNoticesOptions();
  const { data } = useQuery(options);
  const notice = data?.notices.find(item => item.key === "gateway_removed");
  const dismiss = useMutation({
    mutationFn: dismissMigrationNotice,
    onSuccess: (_result, key) => {
      queryClient.setQueryData(options.queryKey, current =>
        current ? { notices: current.notices.filter(item => item.key !== key) } : current
      );
      return queryClient.invalidateQueries({ queryKey: options.queryKey });
    },
    onError: error => toast.error(error.message),
  });

  if (!notice) return null;
  const count = notice.payload.bindings_needing_confirmation;
  return (
    <Alert className="gap-y-1 py-2.5" variant="info">
      <Info aria-hidden="true" />
      <AlertTitle className="flex flex-wrap items-center justify-between gap-2">
        <span>{m.computers_remote_access_was_replaced_by_computers({}, { locale })}</span>
        <div className="flex shrink-0 items-center gap-1.5">
          {count > 0 ? (
            <Link
              className={buttonVariants({ size: "xs", variant: "secondary" })}
              search={{ start: "event" }}
              to="/automations"
            >
              {m.computers_review({}, { locale })}
            </Link>
          ) : null}
          <a
            className={buttonVariants({ size: "xs", variant: "ghost" })}
            href={launchPost}
            rel="noreferrer"
            target="_blank"
          >
            {m.computers_remote_computers_launch_notes({}, { locale })}
          </a>
          <Button
            disabled={dismiss.isPending}
            onClick={() => dismiss.mutate(notice.key)}
            size="xs"
            type="button"
            variant="ghost"
          >
            {m.computers_dismiss({}, { locale })}
          </Button>
        </div>
      </AlertTitle>
      <AlertDescription>
        <p>
          {m.computers_paired_devices_and_connection_profiles_were_removed_set({}, { locale })}
          {count > 0 ? (
            <>
              {" "}
              <span className="font-medium text-fg">
                {count === 1
                  ? m.computers_trigger_one({}, { locale })
                  : m.computers_trigger_many({ count: count.toLocaleString(locale) }, { locale })}
              </span>
            </>
          ) : null}
        </p>
        <p>
          {m.computers_enter({}, { locale })}
          <strong className="font-mono text-fg">GATEWAY3</strong>
          {m.computers_at_pro_checkout_by_january_27_2027_for({}, { locale })}
        </p>
      </AlertDescription>
    </Alert>
  );
}
