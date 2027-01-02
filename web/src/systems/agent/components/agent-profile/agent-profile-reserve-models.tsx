import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { ArrowDown, ArrowRightLeft, ArrowUp, Plus, Trash2 } from "@compozy/ui/icons";
import { useId } from "react";

import {
  HOME_RUN_SUBTITLE_CLASS,
  HOME_RUN_TITLE_CLASS,
} from "@/systems/dashboard/components/home-zone-shape";
import { RuntimeSelector } from "@/systems/runtime";

import { useAgentReserveRows } from "../../hooks/use-agent-reserve-rows";
import type { UseAgentRuntimeEditorResult } from "../../hooks/use-agent-runtime-editor";
import { reserveRouteFromChoice, reserveRouteValue } from "../../lib/agent-reserve-models";

/** The models that answer, in order, when the agent's model reaches its limit. */
export function AgentSetupReserveModels({
  model,
  readOnly,
  fromExtension,
}: {
  model: UseAgentRuntimeEditorResult;
  readOnly: boolean;
  fromExtension: boolean;
}) {
  const locale = useLocale();
  const labelId = useId();
  const { routes, fixedByConfig } = model.reserve;
  const { rows, keys, adding, addRef, listRef, save, add, move, remove } = useAgentReserveRows(
    model.reserve
  );
  const locked = readOnly || fixedByConfig;
  const unavailable =
    model.isPending || model.providersLoading || model.providerOptions.length === 0;

  return (
    <div className="px-4 py-3" data-testid="agent-setup-reserve">
      <span className={HOME_RUN_TITLE_CLASS}>
        <ArrowRightLeft aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        <span className="truncate" id={labelId}>
          {m.agent_reserve_models({}, { locale })}
        </span>
      </span>
      <span className={HOME_RUN_SUBTITLE_CLASS}>
        <span className="wrap-anywhere ps-6">
          {fixedByConfig
            ? m.agent_reserve_models_from_config({}, { locale })
            : fromExtension
              ? m.agent_reserve_models_read_only({}, { locale })
              : m.agent_reserve_models_meaning({}, { locale })}
        </span>
      </span>
      <div className="mt-2 flex flex-col items-start gap-2 ps-6">
        {rows.length === 0 ? (
          <p className="text-small-body text-subtle" data-testid="agent-setup-reserve-empty">
            {m.agent_reserve_models_empty({}, { locale })}
          </p>
        ) : (
          <ol aria-labelledby={labelId} className="flex max-w-full flex-col gap-2" ref={listRef}>
            {rows.map((route, index) => {
              const position = String(index + 1);
              const nameId = `${labelId}-${position}`;
              const value = reserveRouteValue(route);
              const speed = route?.speed ?? "normal";
              return (
                <li className="flex min-w-0 items-center gap-2" key={keys[index]}>
                  <span className="sr-only" id={nameId}>
                    {m.agent_reserve_model_position({ position }, { locale })}
                  </span>
                  <span
                    aria-hidden="true"
                    className="w-4 shrink-0 text-small-body text-subtle tabular-nums"
                  >
                    {position}
                  </span>
                  <RuntimeSelector
                    ariaLabelledby={nameId}
                    className="min-w-0"
                    disabled={unavailable}
                    loading={model.modelCatalogLoading}
                    models={model.runtimeModels}
                    onChange={(next, nextSpeed) => {
                      if (next.provider && next.model) {
                        save(index, reserveRouteFromChoice(route, next, nextSpeed ?? speed));
                      }
                    }}
                    onOpenProviderSettings={model.onOpenProviderSettings}
                    onRefreshCatalog={model.onRefreshCatalog}
                    onSpeedChange={next => {
                      if (route) save(index, reserveRouteFromChoice(route, value, next));
                    }}
                    providers={model.providerOptions}
                    readOnly={locked}
                    refreshing={model.modelCatalogRefreshing}
                    speed={speed}
                    triggerTestId={`agent-setup-reserve-select-${position}`}
                    value={value}
                    variant="small"
                    {...(model.modelCatalogError ? { catalogStatus: model.modelCatalogError } : {})}
                  />
                  {locked || routes.length < 2 || !route ? null : (
                    <span className="flex shrink-0 items-center gap-0.5">
                      <Button
                        aria-label={m.agent_reserve_model_move_up({ position }, { locale })}
                        data-reserve-move={`${index}:-1`}
                        disabled={model.isPending || index === 0}
                        focusableWhenDisabled
                        onClick={() => move(index, -1)}
                        size="icon-sm"
                        type="button"
                        variant="ghost"
                      >
                        <ArrowUp aria-hidden="true" />
                      </Button>
                      <Button
                        aria-label={m.agent_reserve_model_move_down({ position }, { locale })}
                        data-reserve-move={`${index}:1`}
                        disabled={model.isPending || index === routes.length - 1}
                        focusableWhenDisabled
                        onClick={() => move(index, 1)}
                        size="icon-sm"
                        type="button"
                        variant="ghost"
                      >
                        <ArrowDown aria-hidden="true" />
                      </Button>
                    </span>
                  )}
                  {locked ? null : (
                    <Button
                      aria-label={m.agent_reserve_model_remove({ position }, { locale })}
                      className="shrink-0"
                      data-testid={`agent-setup-reserve-remove-${position}`}
                      disabled={model.isPending}
                      onClick={() => remove(index)}
                      size="icon-sm"
                      type="button"
                      variant="ghost"
                    >
                      <Trash2 aria-hidden="true" />
                    </Button>
                  )}
                </li>
              );
            })}
          </ol>
        )}
        {locked ? null : (
          <Button
            data-testid="agent-setup-reserve-add"
            disabled={adding || unavailable}
            focusableWhenDisabled
            onClick={add}
            ref={addRef}
            size="xs"
            type="button"
            variant="neutral"
          >
            <Plus aria-hidden="true" className="size-3" />
            {m.agent_reserve_model_add({}, { locale })}
          </Button>
        )}
      </div>
    </div>
  );
}
