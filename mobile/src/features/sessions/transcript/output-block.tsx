import * as tools from "@compozy/i18n/messages/mobile_tools";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { Text, type TextTone } from "@/components/ui";

import { CodeFrame, ShowRest } from "./code-frame";
import { countText, type CountMessages } from "./messages";

/** Long output starts cut, so one tool call never fills the phone's memory with text (US-013.EC-3). */
const PREVIEW_LINES = 24;
const PREVIEW_CHARS = 2_000;

const SHOW_FULL: CountMessages = {
  one: tools.mobile_tools_show_full_output_one,
  other: tools.mobile_tools_show_full_output_other,
};
const TITLE = { output: tools.mobile_tools_output, errors: tools.mobile_tools_errors } as const;

export interface OutputBlockProps {
  text: string;
  /** The channel that the command printed to. */
  channel?: keyof typeof TITLE;
  tone?: TextTone;
  /** The computer kept only the start of the output. */
  cutOnComputer?: boolean;
}

/** What a command printed. The text is selectable, and the copy button takes all of it. */
export function OutputBlock({
  text,
  channel = "output",
  tone = "secondary",
  cutOnComputer = false,
}: OutputBlockProps) {
  const locale = useLocale();
  const [full, setFull] = useState(false);
  const lines = text.split("\n");
  const long = lines.length > PREVIEW_LINES || text.length > PREVIEW_CHARS;
  const shown =
    long && !full ? lines.slice(0, PREVIEW_LINES).join("\n").slice(0, PREVIEW_CHARS) : text;
  return (
    <>
      <CodeFrame
        title={TITLE[channel]({}, { locale })}
        copyText={text}
        copySubject={channel}
        footer={
          long &&
          !full && (
            <ShowRest
              label={countText(SHOW_FULL, lines.length, locale)}
              onPress={() => setFull(true)}
            />
          )
        }
      >
        <Text variant="code" tone={tone} selectable className="px-3.5">
          {shown}
        </Text>
      </CodeFrame>
      {cutOnComputer && (!long || full) && (
        <Text variant="meta" tone="muted">
          {tools.mobile_tools_rest_on_computer({}, { locale })}
        </Text>
      )}
    </>
  );
}
