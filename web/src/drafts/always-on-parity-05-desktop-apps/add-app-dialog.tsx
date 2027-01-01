/** Add an app: the installed apps for one agent. A refused app stays visible with its reason. */
import { useLocale } from "@compozy/i18n/react";
import { AppWindow, Plus } from "@compozy/ui/icons";
import { useId, useState, type ReactNode } from "react";

import {
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogHeader,
  Field,
  FieldLabel,
  NativeSelect,
  NativeSelectOption,
  SearchInput,
} from "@compozy/ui";

import { useDraftCopy } from "../always-on-parity-shared/hooks/use-draft-copy";
import type { DraftLocale } from "../always-on-parity-shared/locale";
import { AppGlyph } from "./app-glyph";
import { appName, APPS, type Holder, type InstalledApp } from "./apps";
import { DESKTOP_APPS_COPY, type Access } from "./copy";
import { AccessPicker } from "./holders";

const fold = (text: string) =>
  text
    .normalize("NFD")
    .replace(/\p{Diacritic}/gu, "")
    .toLowerCase();

export function AddAppDialog({
  holders,
  initialHolder,
  initialQuery,
  onAccess,
  onClose,
}: {
  holders: readonly Holder[];
  initialHolder: string;
  initialQuery: string;
  onAccess: (holder: string, app: string, access: Access) => void;
  onClose: () => void;
}) {
  const t = useDraftCopy(DESKTOP_APPS_COPY);
  const locale: DraftLocale = useLocale() === "pt-BR" ? "pt-BR" : "en";
  const agentId = useId();
  const [holderId, setHolderId] = useState(initialHolder);
  const [query, setQuery] = useState(initialQuery);
  const holder = holders.find(item => item.id === holderId) ?? holders[0]!;
  const found = APPS.filter(app => fold(appName(app, locale)).includes(fold(query.trim())));
  const open = found.filter(app => !app.refusal);
  const refused = found.filter(app => app.refusal);

  return (
    <Dialog onOpenChange={next => !next && onClose()} open>
      <DialogContent
        className={`grid-rows-[auto_auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm", { fill: true })}`}
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader icon={AppWindow} onClose={onClose} title={t.addTitle} />
        <div className="flex flex-col gap-3 border-b border-line-soft px-5 py-4">
          <Field>
            <FieldLabel htmlFor={agentId}>{t.agent}</FieldLabel>
            <NativeSelect
              className="w-full"
              id={agentId}
              onChange={event => setHolderId(event.target.value)}
              value={holder.id}
            >
              {holders.map(item => (
                <NativeSelectOption key={item.id} value={item.id}>
                  {t.agentIn(item.agent.label, item.project)}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
          <SearchInput
            aria-label={t.search}
            autoComplete="off"
            containerClassName="w-full min-w-0"
            onChange={setQuery}
            placeholder={t.search}
            value={query}
          />
        </div>
        <EntityDialogBody className="flex flex-col gap-4 py-2">
          {open.length > 0 ? (
            <ul>
              {open.map(app => {
                const name = appName(app, locale);
                const grant = holder.grants.find(item => item.app === app.id);
                return (
                  <AppLine app={app} key={app.id} name={name}>
                    {grant ? (
                      <AccessPicker
                        label={t.access(name)}
                        onChange={access => onAccess(holder.id, app.id, access)}
                        value={grant.access}
                      />
                    ) : (
                      <Button
                        aria-label={t.addNamed(name)}
                        onClick={() => onAccess(holder.id, app.id, "read")}
                        size="xs"
                        type="button"
                        variant="ghost"
                      >
                        <Plus aria-hidden="true" />
                        {t.addOne}
                      </Button>
                    )}
                  </AppLine>
                );
              })}
            </ul>
          ) : null}
          {refused.length > 0 ? (
            <section aria-label={t.refused} data-focus="refused">
              <h3 className="pt-2 pb-1 text-form-label font-medium text-muted-foreground">
                {t.refused}
              </h3>
              <ul>
                {refused.map(app => (
                  <AppLine
                    app={app}
                    key={app.id}
                    name={appName(app, locale)}
                    reason={app.refusal ? t.refusals[app.refusal] : undefined}
                  />
                ))}
              </ul>
            </section>
          ) : null}
          {found.length === 0 ? (
            <p className="py-8 text-center text-small-body text-muted-foreground">
              {t.noMatch(query.trim())}
            </p>
          ) : null}
        </EntityDialogBody>
        <DialogFooter className="min-h-editor-footer items-center gap-3" variant="ruled">
          <p className="me-auto text-form-hint text-pretty text-muted-foreground max-[760px]:order-last">
            {t.dialogHint}
          </p>
          <Button
            className="max-[760px]:min-h-button-cta-lg max-[760px]:w-full"
            onClick={onClose}
            type="button"
            variant="primary"
          >
            {t.done}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function AppLine({
  app,
  name,
  reason,
  children,
}: {
  app: InstalledApp;
  name: string;
  reason?: string;
  children?: ReactNode;
}) {
  return (
    <li
      className="flex min-h-11 items-center gap-2.5 py-1.5"
      data-disabled={reason ? true : undefined}
    >
      <span className={reason ? "opacity-50" : undefined}>
        <AppGlyph app={app} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span
          className={
            reason
              ? "text-body wrap-anywhere text-muted-foreground"
              : "text-body font-medium wrap-anywhere text-fg"
          }
        >
          {name}
        </span>
        {reason ? <span className="text-form-label text-pretty text-subtle">{reason}</span> : null}
      </span>
      {children}
    </li>
  );
}
