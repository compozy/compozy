import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";

import type { RolesDisclosure } from "../hooks/use-roles-disclosure";
import type { RolesRuntimeOptions } from "../hooks/use-roles-runtime-options";
import { type RoleRuntimeValue } from "../lib/roles-config";
import type { RoleViewModel } from "../lib/roles-view-model";
import type { RoleName } from "../types";
import { RolePanel } from "./role-panel";
import { LIST_CLASS, LIST_HEAD_CLASS, LIST_PANEL_CLASS } from "./role-list-classes";

const TEST_PREFIX = "settings-page-roles";
export interface RoleListProps {
  roles: readonly RoleViewModel[];
  options: RolesRuntimeOptions;
  disclosure: RolesDisclosure;
  validationErrors: Record<string, string>;
  disabled?: boolean;
  draftRevision?: number;
  setRoleEnabled: (role: RoleName, enabled: boolean) => void;
  setRoleAgent: (role: RoleName, agent: string) => void;
  setRoleField: (role: RoleName, field: string, value: string | number | boolean) => void;
  setRoleRuntime: (role: RoleName, value: RoleRuntimeValue) => void;
  clearRuntime: (role: RoleName) => void;
  setNumberFieldValidity: (id: string) => (message: string | null) => void;
  addFallback: (role: RoleName) => void;
  removeFallback: (role: RoleName, index: number) => void;
  updateFallback: (role: RoleName, index: number, value: RoleRuntimeValue) => void;
  registerFieldRef: (id: string) => (element: HTMLElement | null) => void;
}

function summarize(roles: readonly RoleViewModel[], locale: Locale): string {
  const off = roles.filter(role => !role.enabled).length;
  const roleCount = (
    roles.length === 1 ? m.settings_providers_roles_one : m.settings_providers_roles_many
  )({ count: roles.length.toLocaleString(locale) }, { locale });
  return off > 0
    ? m.settings_providers_role_count_off_off({ role_count: roleCount, off }, { locale })
    : roleCount;
}

/** The background roles as one list of disclosure rows. */
export function RoleList({ roles, disclosure, ...panelProps }: RoleListProps) {
  const locale = useLocale();

  const allExpanded = roles.every(role => disclosure.isOpen(role.role));

  return (
    <section className={LIST_CLASS}>
      <header className={LIST_HEAD_CLASS}>
        <span
          className="text-small-body text-muted-foreground"
          data-testid={`${TEST_PREFIX}-count`}
        >
          {summarize(roles, locale)}
        </span>
        <Button
          type="button"
          size="sm"
          variant="link"
          data-testid={`${TEST_PREFIX}-expand-toggle`}
          onClick={allExpanded ? disclosure.collapseAll : disclosure.expandAll}
        >
          {allExpanded
            ? m.settings_providers_collapse_all({}, { locale })
            : m.settings_providers_expand_all({}, { locale })}
        </Button>
      </header>
      <div className={LIST_PANEL_CLASS}>
        {roles.map(vm => (
          <RolePanel
            key={vm.role}
            vm={vm}
            open={disclosure.isOpen(vm.role)}
            onOpenChange={open => disclosure.setOpen(vm.role, open)}
            {...panelProps}
          />
        ))}
      </div>
    </section>
  );
}
