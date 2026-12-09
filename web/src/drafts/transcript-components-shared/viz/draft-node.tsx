/**
 * AffectUI `email-draft-clean.tsx` port for agent-written emails, social posts, and messages.
 *
 * Displays hairline metadata fields (`To`, `Channel`, `Subject`, etc.), a client-local segmented
 * variant switcher (e.g. `LinkedIn` vs `X thread`), and the formatted draft body inside one
 * quiet surface. Exposes `DraftBodyContext` so sibling card `actions` (`Copy`, `Send to session`)
 * always operate on whichever variant the operator currently selected.
 */
import { createContext, useContext, useEffect, useState, type ReactNode } from "react";

import { Markdown, cn } from "@compozy/ui";

import type { DraftNode } from "../types";

interface DraftContextValue {
  activeBody: string | null;
  activeLabel: string | null;
  setActiveDraft: (body: string, label: string | null) => void;
}

const DraftContext = createContext<DraftContextValue | null>(null);

export function DraftBodyProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<{ body: string | null; label: string | null }>({
    body: null,
    label: null,
  });

  const setActiveDraft = (body: string, label: string | null) => {
    setState(prev => (prev.body === body && prev.label === label ? prev : { body, label }));
  };

  return (
    <DraftContext.Provider
      value={{ activeBody: state.body, activeLabel: state.label, setActiveDraft }}
    >
      {children}
    </DraftContext.Provider>
  );
}

export function useActiveDraft(): DraftContextValue | null {
  return useContext(DraftContext);
}

const KIND_LABELS: Record<DraftNode["props"]["kind"], string> = {
  email: "Email draft",
  post: "Post draft",
  message: "Message draft",
};

export function DraftNodeView({ kind, fields, body, variants }: DraftNode["props"]) {
  const draftCtx = useActiveDraft();
  const [selectedId, setSelectedId] = useState<string>(variants?.[0]?.id ?? "");

  const activeVariant =
    variants && variants.length > 0
      ? variants.find(v => v.id === selectedId) ?? variants[0]!
      : null;

  const shownFields = activeVariant?.fields ?? fields;
  const shownBody = activeVariant?.body ?? body;
  const activeLabel = activeVariant?.label ?? null;

  useEffect(() => {
    draftCtx?.setActiveDraft(shownBody, activeLabel);
  }, [draftCtx, shownBody, activeLabel]);

  return (
    <div
      className="flex min-w-0 flex-col overflow-hidden rounded-md bg-surface-2/40 shadow-hairline-inset"
      data-slot="component-block-draft"
    >
      {/* Top bar: metadata fields + variant switch */}
      {shownFields.length > 0 || (variants && variants.length > 1) ? (
        <div className="flex flex-col gap-2 border-b border-line-soft px-3.5 py-2.5">
          {variants && variants.length > 1 ? (
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-eyebrow font-medium text-subtle">{KIND_LABELS[kind]}</span>
              <div
                aria-label="Draft variant"
                className="inline-flex items-center gap-0.5 rounded-sm bg-surface-2 p-0.5 shadow-hairline-inset"
                role="radiogroup"
              >
                {variants.map(variant => {
                  const selected = variant.id === activeVariant?.id;
                  return (
                    <button
                      aria-checked={selected}
                      className={cn(
                        "h-6 cursor-pointer rounded-xxs px-2.5 text-transcript-caption font-medium transition-colors duration-100 focus-visible:shadow-focus-ring focus-visible:outline-none",
                        selected
                          ? "bg-card text-fg-strong shadow-hairline"
                          : "bg-transparent text-muted-foreground hover:text-fg"
                      )}
                      key={variant.id}
                      onClick={() => setSelectedId(variant.id)}
                      role="radio"
                      type="button"
                    >
                      {variant.label}
                    </button>
                  );
                })}
              </div>
            </div>
          ) : null}

          {shownFields.length > 0 ? (
            <dl className="m-0 grid gap-y-1">
              {shownFields.map((field, index) => (
                <div
                  className="grid grid-cols-[minmax(56px,auto)_minmax(0,1fr)] items-baseline gap-x-3 text-meta leading-5"
                  key={`${field.label}-${index}`}
                >
                  <dt className="truncate text-subtle">{field.label}</dt>
                  <dd className="m-0 min-w-0 truncate font-medium text-fg" title={field.value}>
                    {field.value}
                  </dd>
                </div>
              ))}
            </dl>
          ) : null}
        </div>
      ) : null}

      {/* Draft prose body */}
      <div className="px-3.5 py-3">
        <Markdown className="text-small-body leading-5 text-fg" compact>
          {shownBody}
        </Markdown>
      </div>
    </div>
  );
}
