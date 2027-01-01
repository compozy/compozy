import { ArrowRight } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";
import type { ComponentProps } from "react";

import { Button } from "@compozy/ui";

import type { AutomationRunLink } from "../../lib/automation-run-model";

function runLinkProps(link: AutomationRunLink) {
  switch (link.kind) {
    case "loop-run":
      return {
        to: "/loop-runs/$runId",
        params: { runId: link.id },
        search: link.workspaceId ? { workspace: link.workspaceId } : {},
      } as const;
    case "session":
      return { to: "/session/$id", params: { id: link.id } } as const;
  }
}

interface AutomationRunLinkButtonProps extends Omit<
  ComponentProps<typeof Button>,
  "children" | "render"
> {
  link: AutomationRunLink;
}

/** Opens what a run produced: its session or its Loop run. */
export function AutomationRunLinkButton({ link, ...props }: AutomationRunLinkButtonProps) {
  return (
    <Button
      nativeButton={false}
      render={<Link {...runLinkProps(link)} />}
      size="xs"
      variant="neutral"
      {...props}
    >
      <ArrowRight aria-hidden="true" />
      {link.label}
    </Button>
  );
}
