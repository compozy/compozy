/** Then run: one action of `HEARTBEAT.md` that this schedule may run without a question. */
import { Check, FileText, ListChecks, TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Field,
  FieldDescription,
  FieldLabel,
  Pill,
  RadioCardGroup,
  type RadioCardGroupOption,
} from "@compozy/ui";

import { useDraftCopy } from "../always-on-parity-shared/locale";
import { AUTOMATION_COPY } from "./copy";

export type ThenRunState = "chosen" | "needs-permission" | "missing" | "empty";

export const THEN_RUN_ACTION: Record<ThenRunState, string> = {
  chosen: "draft-replies",
  "needs-permission": "credit-shipping",
  missing: "gone",
  empty: "none",
};

/** The only action of the example that the person has not allowed yet. */
export const BLOCKED = "credit-shipping";

export function ThenRun({
  state,
  action,
  onAction,
}: {
  state: ThenRunState;
  action: string;
  onAction: (action: string) => void;
}) {
  const t = useDraftCopy(AUTOMATION_COPY);

  const card = { className: "px-3.5 py-3", titleClassName: "whitespace-normal" };
  const options: RadioCardGroupOption<string>[] = [
    { ...card, value: "none", title: t.nothing, description: t.nothingLine },
    ...t.actions.map(item => ({
      ...card,
      value: item.id,
      title: item.title,
      description: item.line,
      badge:
        item.id === BLOCKED ? (
          <Pill tone="warning">{t.needsPermission}</Pill>
        ) : (
          <Pill tone="neutral">
            <Check aria-hidden="true" />
            {t.allowed}
          </Pill>
        ),
    })),
    ...(state === "missing"
      ? [
          {
            ...card,
            value: "gone",
            title: t.actionGone,
            description: t.actionGoneLine,
            badge: (
              <Pill tone="warning">
                <TriangleAlert aria-hidden="true" />
                {t.notFound}
              </Pill>
            ),
          },
        ]
      : []),
  ];

  return (
    <Field data-testid="automation-then-run">
      <FieldLabel id="automation-then-run-label">{t.thenRun}</FieldLabel>
      <FieldDescription>{t.thenRunHint}</FieldDescription>
      {state === "empty" ? (
        <Alert variant="neutral">
          <ListChecks aria-hidden="true" className="size-4" />
          <AlertTitle>{t.noActions}</AlertTitle>
          <AlertDescription>{t.noActionsBody}</AlertDescription>
          <AlertActions>
            <OpenHeartbeat />
          </AlertActions>
        </Alert>
      ) : (
        <RadioCardGroup
          aria-labelledby="automation-then-run-label"
          className="grid-cols-1 gap-2"
          onValueChange={onAction}
          options={options}
          value={action}
        />
      )}
      {action === BLOCKED ? (
        <Alert variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>{t.permissionTitle}</AlertTitle>
          <AlertDescription>{t.permissionBody}</AlertDescription>
          <AlertActions>
            <OpenHeartbeat />
          </AlertActions>
        </Alert>
      ) : null}
      {action === "gone" ? (
        <FieldDescription className="text-warning">{t.actionGoneBody}</FieldDescription>
      ) : null}
    </Field>
  );
}

function OpenHeartbeat() {
  const t = useDraftCopy(AUTOMATION_COPY);
  return (
    <Button size="xs" type="button" variant="secondary">
      <FileText aria-hidden="true" />
      {t.openHeartbeat}
    </Button>
  );
}
