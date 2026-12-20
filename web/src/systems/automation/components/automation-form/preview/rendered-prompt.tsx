import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { FileText } from "@compozy/ui/icons";

import { Eyebrow } from "@compozy/ui";

import type { RenderToken, TemplateToken } from "../../../lib/trigger-template";
import { PreviewCard } from "./preview-card";

function RenderedTokens({ tokens }: { tokens: RenderToken[] }) {
  return (
    <>
      {tokens.map(token => {
        if (token.type === "text") {
          return <span key={token.id}>{token.value}</span>;
        }
        if (token.type === "var") {
          return (
            <span
              key={token.id}
              className="rounded-[3px] bg-surface-2 px-0.5 font-mono text-form-hint text-fg-strong ring-1 ring-line-soft ring-inset"
            >
              {token.value}
            </span>
          );
        }
        return (
          <span
            key={token.id}
            className="rounded-[3px] bg-destructive-tint px-0.5 font-mono text-form-hint text-destructive"
          >
            {`‹${token.name}?›`}
          </span>
        );
      })}
    </>
  );
}

interface RenderedPromptProps {
  rendered: RenderToken[];
  templateTokens: TemplateToken[];
}

/** The prompt with variables substituted (missing flagged) over the tinted source. */
export function RenderedPrompt({ rendered, templateTokens }: RenderedPromptProps) {
  const locale = useLocale();

  return (
    <PreviewCard icon={FileText} label={m.automation_prompt_the_agent_receives({}, { locale })}>
      <div className="text-small-body leading-relaxed whitespace-pre-wrap text-fg">
        <RenderedTokens tokens={rendered} />
      </div>
      <div className="mt-2.5 border-t border-line-soft pt-2.5">
        <Eyebrow className="text-faint">{m.automation_template({}, { locale })}</Eyebrow>
        <p className="mt-1.5 font-mono text-mono-id leading-relaxed whitespace-pre-wrap text-subtle">
          {templateTokens.map(token =>
            token.type === "var" ? (
              <span key={token.id} className="text-brand-strong">
                {token.value}
              </span>
            ) : (
              <span key={token.id}>{token.value}</span>
            )
          )}
        </p>
      </div>
    </PreviewCard>
  );
}
