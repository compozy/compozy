import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { useAui } from "@assistant-ui/react";
import { InputGroupButton } from "@compozy/ui";
import { Paperclip } from "@compozy/ui/icons";
import { useRef, type ComponentProps } from "react";

export type SessionAttachButtonViewProps = ComponentProps<typeof InputGroupButton>;

export function SessionAttachButtonView({
  disabled = false,
  className,
  title: providedTitle,
  ...props
}: SessionAttachButtonViewProps) {
  const locale = useLocale();
  const title = providedTitle ?? m.web_chat_attach_files({}, { locale });

  return (
    <InputGroupButton
      size="tool-icon"
      aria-label={m.web_chat_attach_files({}, { locale })}
      title={title}
      data-testid="composer-attach-button"
      disabled={disabled}
      className={className}
      {...props}
    >
      <Paperclip />
    </InputGroupButton>
  );
}

export function SessionAttachButton({ disabled = false }: { disabled?: boolean }) {
  const locale = useLocale();

  const aui = useAui();
  const inputRef = useRef<HTMLInputElement>(null);

  return (
    <>
      <input
        ref={inputRef}
        type="file"
        aria-label={m.web_chat_choose_attachments({}, { locale })}
        multiple
        className="sr-only"
        tabIndex={-1}
        onChange={event => {
          const files = Array.from(event.target.files ?? []);
          event.target.value = "";
          for (const file of files) {
            void aui.composer.addAttachment(file);
          }
        }}
      />
      <SessionAttachButtonView disabled={disabled} onClick={() => inputRef.current?.click()} />
    </>
  );
}
