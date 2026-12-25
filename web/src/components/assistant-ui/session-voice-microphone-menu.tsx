import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
  InputGroupButton,
} from "@compozy/ui";
import { ChevronDown } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import type { MicrophoneOption } from "@/systems/session/lib/voice-microphone";

export interface MicrophoneMenuProps {
  /** The system's name for the microphone being recorded; empty when unknown. */
  name: string;
  options: readonly MicrophoneOption[];
  selectedId: string;
  onSelect: (id: string) => void;
}

/**
 * The recording status doubles as the microphone picker: it names the microphone in use and
 * switches to another one without stopping the dictation.
 */
export function MicrophoneMenu({
  status,
  microphone,
}: {
  status: ReactNode;
  microphone: MicrophoneMenuProps;
}) {
  const locale = useLocale();

  const { name, options, selectedId, onSelect } = microphone;
  const label =
    name === ""
      ? m.web_chat_microphone({}, { locale })
      : m.web_chat_microphone_name({ name }, { locale });
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <InputGroupButton
            size="tool-icon"
            className="w-auto gap-0.5 rounded-full px-1"
            aria-label={label}
            title={label}
            data-testid="composer-voice-microphone"
          />
        }
      >
        {status}
        <ChevronDown aria-hidden="true" className="size-3 text-subtle" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-72">
        <DropdownMenuGroup>
          <DropdownMenuLabel>{m.web_chat_microphone({}, { locale })}</DropdownMenuLabel>
          <DropdownMenuRadioGroup value={selectedId} onValueChange={next => onSelect(String(next))}>
            {options.map(option => (
              <DropdownMenuRadioItem
                data-testid="composer-voice-microphone-option"
                key={option.id || "default"}
                value={option.id}
              >
                <span className="truncate">{option.label}</span>
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
