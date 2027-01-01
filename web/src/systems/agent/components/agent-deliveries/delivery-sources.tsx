/** The sessions that a delivery came from. The strongest and newest one reads first. */
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Disclosure, Time } from "@compozy/ui";
import { Link } from "@tanstack/react-router";

import { isSingular } from "@/lib/plural";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

import type { AgentDeliverySource } from "../../types";

function sourceKey(source: AgentDeliverySource) {
  return [source.session_id, source.session_title, source.turn_id, source.at].join("-");
}

function DeliverySource({ source }: { source: AgentDeliverySource }) {
  const locale = useLocale();
  const title = source.session_title || m.agent_deliveries_untitled_session({}, { locale });
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-1.5 text-small-body text-muted-foreground">
      {source.session_id && !source.session_deleted ? (
        <Link
          className="rounded-xs wrap-anywhere text-fg outline-none hover:underline focus-visible:shadow-focus-ring"
          params={{ name: source.agent, id: source.session_id }}
          search={{ workspace: workspaceSelectorForScope(ownerDataScope(source.workspace_id)) }}
          to="/agents/$name/sessions/$id"
        >
          {title}
        </Link>
      ) : (
        <span className="wrap-anywhere">
          {m.agent_deliveries_session_deleted({ title }, { locale })}
        </span>
      )}
      <span aria-hidden="true">·</span>
      <span className="wrap-anywhere">
        {source.workspace_id ? source.workspace_name : m.agent_user({}, { locale })}
      </span>
      <span aria-hidden="true">·</span>
      <Time iso={source.at} />
    </span>
  );
}

export function DeliverySources({ sources }: { sources: readonly AgentDeliverySource[] }) {
  const locale = useLocale();
  const [first, ...rest] = sources;
  if (!first) return null;
  const count = rest.length.toLocaleString(locale);
  return (
    <>
      <DeliverySource source={first} />
      {rest.length > 0 ? (
        <Disclosure
          label={
            isSingular(rest.length, locale)
              ? m.agent_deliveries_more_sources_one({ count }, { locale })
              : m.agent_deliveries_more_sources_many({ count }, { locale })
          }
        >
          <ul className="flex flex-col gap-1">
            {rest.map(source => (
              <li key={sourceKey(source)}>
                <DeliverySource source={source} />
              </li>
            ))}
          </ul>
        </Disclosure>
      ) : null}
    </>
  );
}
