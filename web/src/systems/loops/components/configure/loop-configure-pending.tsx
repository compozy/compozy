import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertActions,
  AlertDescription,
  EntityDialogBody,
  FormSection,
  Skeleton,
  SkeletonRegion,
  SkeletonText,
} from "@compozy/ui";

import { placeholderSlots } from "../../lib/placeholder-slots";
import { LoopConfigureFooter, LoopConfigureHeader } from "./loop-configure-chrome";
import { LoopConfigureStrategy } from "./loop-configure-strategy";
import { LoopConfigureSwitchRowSkeleton } from "./loop-configure-switch-row";
import { LoopWorktreeSectionSkeleton } from "./loop-worktree-section";

const noop = () => undefined;

interface LoopConfigurePendingProps {
  /** The Loop's name, known from the route before any read answers. */
  name: string;
  onClose: () => void;
}

/**
 * The configure dialog's content before the Loop and its settings have answered. The header and
 * footer are the real ones (the footer's actions wait), the section headings and strategy cards
 * are static and real, and the fields are placeholders. It renders inside the same `Dialog` the
 * loaded form does, so the dialog does not close and reopen when the settings arrive.
 */
export function LoopConfigurePending({ name, onClose }: LoopConfigurePendingProps) {
  const locale = useLocale();

  return (
    <>
      <LoopConfigureHeader name={name} onClose={onClose} />
      <EntityDialogBody
        className="@container/configure flex flex-col"
        data-testid="loop-configure-loading"
      >
        <SkeletonRegion className="flex flex-col" label={m.loops_loading_settings({}, { locale })}>
          <Alert role="none" variant="neutral">
            <AlertDescription>
              {m.loops_steps_inputs_and_the_goal_stay_fixed_here({}, { locale })}
            </AlertDescription>
            <AlertActions>
              <Skeleton className="h-button-sm w-44" />
            </AlertActions>
          </Alert>
          <FormSection title={m.loops_checks({}, { locale })}>
            <div className="flex flex-col overflow-hidden rounded-lg bg-sunken">
              {placeholderSlots("check", 2).map(slot => (
                <LoopConfigureSwitchRowSkeleton key={slot.id} />
              ))}
            </div>
          </FormSection>
          <FormSection title={m.loops_your_approval({}, { locale })}>
            <div className="overflow-hidden rounded-lg bg-sunken">
              <LoopConfigureSwitchRowSkeleton
                description={false}
                title={m.loops_ask_me_before_finishing({}, { locale })}
              />
            </div>
          </FormSection>
          <FormSection title={m.loops_if_a_round_fails({}, { locale })}>
            <LoopConfigureStrategy disabled onChange={noop} value={null} />
          </FormSection>
          <LoopWorktreeSectionSkeleton />
          <FormSection title={m.loops_limits({}, { locale })}>
            <div className="grid grid-cols-1 gap-x-4 gap-y-3 @md/configure:grid-cols-2">
              {placeholderSlots("limit", 6).map(slot => (
                <div className="flex flex-col gap-1.5" key={slot.id}>
                  <SkeletonText className="w-28 text-form-label" />
                  <Skeleton className="h-input w-full" />
                </div>
              ))}
            </div>
          </FormSection>
        </SkeletonRegion>
      </EntityDialogBody>
      <LoopConfigureFooter onCancel={onClose} />
    </>
  );
}
