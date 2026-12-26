import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { ArrowDown, ArrowUp, Trash2, TriangleAlert } from "@compozy/ui/icons";

import { Button, MonoId, Pill, StateGlyph, Switch, toast } from "@compozy/ui";

import {
  displayedRemoteScopes,
  type ComputerRouteFixture,
  type RemoteScope,
} from "../lib/remote-computers-types";

const ROUTE_KIND_LABEL = (locale: Locale): Record<ComputerRouteFixture["kind"], string> => ({
  get direct() {
    return m.computers_direct_lan({}, { locale });
  },
  ssh: "SSH",
  get cloud() {
    return m.computers_hosted_route({}, { locale });
  },
});

export interface ComputerDetailsRoutesTabProps {
  computerName: string;
  routes: readonly ComputerRouteFixture[];
  showReorder?: boolean;
  onMoveRoute?: (routeId: string, direction: "up" | "down") => void;
  onRemoveRoute?: (routeId: string) => void;
}

/** Ordered priority list of routes (`LAN` > `SSH` > `Hosted route`) with `In use`, `Learned`, and mismatch warnings. */
export function ComputerDetailsRoutesTab({
  computerName,
  routes,
  showReorder = true,
  onMoveRoute,
  onRemoveRoute,
}: ComputerDetailsRoutesTabProps) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-4" data-slot="computer-details-routes-tab">
      <p className="text-small-body text-muted-foreground">
        {m.computers_compozyos_tries_routes_in_priority_order_and_switches({}, { locale })}{" "}
        <span className="font-medium text-fg">{computerName}</span>
        {m.computers_is_on_the_same_network({}, { locale })}
      </p>

      <ol className="flex flex-col divide-y divide-line-soft border-t border-line-soft">
        {routes.map((route, idx) => {
          const canRemove = route.learned && routes.length > 1;
          return (
            <li className="flex flex-col gap-1.5 py-3" data-route-id={route.id} key={route.id}>
              <div className="flex items-start justify-between gap-2">
                <div className="flex min-w-0 flex-1 items-start gap-2.5">
                  <span className="mt-0.5 w-4 shrink-0 text-eyebrow text-faint tabular-nums">
                    {idx + 1}.
                  </span>
                  <div className="flex min-w-0 flex-1 flex-col gap-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="text-small-body font-medium text-fg-strong">
                        {ROUTE_KIND_LABEL(locale)[route.kind]}
                      </span>
                      {route.inUse ? (
                        <Pill size="xs" tone="success">
                          {m.computers_in_use({}, { locale })}
                        </Pill>
                      ) : null}
                      {route.learned ? (
                        <Pill size="xs" tone="neutral">
                          {m.computers_found_automatically({}, { locale })}
                        </Pill>
                      ) : null}
                    </div>
                    <MonoId
                      className="max-w-full text-muted-foreground"
                      copy
                      preserveCase
                      value={route.address}
                    />
                  </div>
                </div>

                <div className="flex shrink-0 items-center gap-0.5">
                  {showReorder ? (
                    <>
                      <Button
                        aria-label={m.computers_move_value_route_up(
                          { value: String(ROUTE_KIND_LABEL(locale)[route.kind]) },
                          { locale }
                        )}
                        disabled={idx === 0}
                        onClick={() => onMoveRoute?.(route.id, "up")}
                        size="icon-xs"
                        type="button"
                        variant="ghost"
                      >
                        <ArrowUp aria-hidden="true" className="size-3.5" />
                      </Button>
                      <Button
                        aria-label={m.computers_move_value_route_down(
                          { value: String(ROUTE_KIND_LABEL(locale)[route.kind]) },
                          { locale }
                        )}
                        disabled={idx === routes.length - 1}
                        onClick={() => onMoveRoute?.(route.id, "down")}
                        size="icon-xs"
                        type="button"
                        variant="ghost"
                      >
                        <ArrowDown aria-hidden="true" className="size-3.5" />
                      </Button>
                    </>
                  ) : null}
                  <Button
                    aria-label={m.computers_remove_value_route(
                      { value: String(ROUTE_KIND_LABEL(locale)[route.kind]) },
                      { locale }
                    )}
                    disabled={!canRemove}
                    onClick={() => onRemoveRoute?.(route.id)}
                    size="icon-xs"
                    title={
                      canRemove
                        ? m.computers_remove_learned_route({}, { locale })
                        : route.learned
                          ? m.computers_cant_remove_the_last_route({}, { locale })
                          : m.computers_configured_routes_stay_while_this_computer_is_added(
                              {},
                              { locale }
                            )
                    }
                    type="button"
                    variant="ghost"
                  >
                    <Trash2 aria-hidden="true" className="size-3.5" />
                  </Button>
                </div>
              </div>

              {route.identityMismatch ? (
                <div className="ms-6.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-meta">
                  <span className="inline-flex items-center gap-1.5 font-medium text-warning">
                    <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0" />
                    <span>{m.computers_different_computer_at_this_address({}, { locale })}</span>
                  </span>
                  <span className="text-muted-foreground">
                    {m.computers_no_credentials_were_sent({}, { locale })}
                  </span>
                  {canRemove ? (
                    <button
                      className="cursor-pointer font-medium text-fg underline-offset-3 hover:underline focus-visible:shadow-focus-ring focus-visible:outline-none"
                      onClick={() => onRemoveRoute?.(route.id)}
                      type="button"
                    >
                      {m.computers_remove({}, { locale })}
                    </button>
                  ) : null}
                </div>
              ) : route.lastError ? (
                <p className="ml-6.5 text-meta text-muted-foreground">{route.lastError}</p>
              ) : null}
            </li>
          );
        })}
      </ol>
    </div>
  );
}

export interface ComputerDetailsPermissionsTabProps {
  computerName: string;
  currentDeviceName?: string;
  scopes: readonly RemoteScope[];
  /** When true, renders interactive switches (admin editing device scopes on this computer). */
  editable?: boolean;
  suppressToast?: boolean;
  onToggleScope?: (scope: RemoteScope, next: boolean) => void;
}

/**
 * Effective permissions for this device on `<name>`, supporting both read-only
 * inspection (`_uiux.md` U7) and admin scope editing (`brief-lanes.md` Screen 04).
 */
export function ComputerDetailsPermissionsTab({
  computerName,
  currentDeviceName,
  scopes,
  editable = false,
  suppressToast = false,
  onToggleScope,
}: ComputerDetailsPermissionsTabProps) {
  const locale = useLocale();

  const scopeOptions = displayedRemoteScopes(locale);
  const granted = new Set(scopes);
  const allowedCount = scopeOptions.filter(item => granted.has(item.scope)).length;

  return (
    <div className="flex flex-col gap-4" data-slot="computer-details-permissions-tab">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-small-body text-muted-foreground">
          {editable
            ? m.computers_choose_what_current_device_name_is_allowed_to(
                {
                  current_device_name: currentDeviceName || m.computers_this_device({}, { locale }),
                  computer_name: computerName,
                },
                { locale }
              )
            : m.computers_permissions_granted_to_this_device_on_computer_name(
                { computer_name: computerName },
                { locale }
              )}
        </p>
        <Pill size="xs" tone="neutral">
          {allowedCount}
          {m.computers_of_9({}, { locale })}
          {scopeOptions.length}
          {m.computers_allowed({}, { locale })}
        </Pill>
      </div>

      <div className="overflow-hidden rounded-lg border border-line bg-card">
        {scopeOptions.map(item => {
          const allowed = granted.has(item.scope);
          return (
            <div
              className="flex min-h-13 items-center justify-between gap-3 border-b border-line-soft px-3.5 py-2.5 last:border-b-0"
              key={item.scope}
            >
              <div className="flex min-w-0 flex-1 items-start gap-2.5">
                {!editable ? (
                  <span className="mt-1 shrink-0">
                    <StateGlyph size="sm" state={allowed ? "done" : "stopped"} />
                  </span>
                ) : null}
                <div className="flex min-w-0 flex-col gap-0.5">
                  <span
                    className={
                      allowed || editable
                        ? "text-small-body font-medium text-fg"
                        : "text-small-body font-medium text-muted-foreground"
                    }
                  >
                    {item.label}
                  </span>
                  <span className="text-meta text-muted-foreground">{item.consequence}</span>
                </div>
              </div>

              {editable ? (
                <Switch
                  aria-label={m.computers_label_on_computer_name(
                    { label: item.label, computer_name: computerName },
                    { locale }
                  )}
                  checked={allowed}
                  onCheckedChange={next => {
                    onToggleScope?.(item.scope, next);
                    if (!suppressToast) {
                      toast.message(
                        next
                          ? m.computers_allowed_label_on_computer_name(
                              {
                                label: item.label,
                                computer_name: computerName,
                              },
                              { locale }
                            )
                          : m.computers_turned_off_label_on_computer_name(
                              {
                                label: item.label,
                                computer_name: computerName,
                              },
                              { locale }
                            )
                      );
                    }
                  }}
                  size="sm"
                />
              ) : (
                <span
                  className={
                    allowed
                      ? "shrink-0 text-meta font-medium text-fg"
                      : "shrink-0 text-meta text-faint"
                  }
                >
                  {allowed
                    ? m.computers_allowed_9({}, { locale })
                    : m.computers_not_granted({}, { locale })}
                </span>
              )}
            </div>
          );
        })}
      </div>

      <p className="text-meta text-muted-foreground">
        {editable
          ? m.computers_turning_off_a_permission_takes_effect_right_away(
              { computer_name: computerName },
              { locale }
            )
          : m.computers_controls_for_missing_permissions_stay_hidden_in_remote(
              { computer_name: computerName },
              { locale }
            )}
      </p>
    </div>
  );
}
