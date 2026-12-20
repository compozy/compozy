import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
/** S9: the container that reads a proposed skill's review and hands it to the card view. */
import { Skeleton } from "@compozy/ui";

import { useAgentInstancesState, useAgentSkillReview } from "@/systems/agent";

import type { ReportAgent } from "../../../lib/session-report-identity";
import { Notice } from "./report-entry";
import { SkillReviewCardView } from "./skill-review-card-view";

export function SkillReviewCard({
  agent,
  when,
  reviewId,
  instanceId,
}: {
  agent: ReportAgent;
  when: string;
  reviewId: string;
  /** The instance that proposed it: the review route answers only under its profile. */
  instanceId: string;
}) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const { instances, settled } = useAgentInstancesState(computerId);
  const instance = instances.find(candidate => candidate.id === instanceId);
  // Wait for the instance read, so nothing goes out under the default profile by mistake.
  const view = useAgentSkillReview(
    settled
      ? {
          id: instance || !isRemoteComputerId(computerId) ? reviewId : "",
          profile: instance?.profile_name,
          ...(isRemoteComputerId(computerId) ? { computerId } : {}),
        }
      : null
  );
  if (view.loading) return <Skeleton className="h-28 w-full rounded-lg" />;
  if (view.loadError || !view.review) {
    return (
      <Notice
        agent={agent}
        body={m.session_background_i_proposed_a_skill_but_it_couldnt_be({}, { locale })}
        title={m.session_background_a_skill_is_waiting_for_review({}, { locale })}
        when={when}
      />
    );
  }
  return <SkillReviewCardView agent={agent} view={view} when={when} />;
}
