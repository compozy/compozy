import { Text as NativeText } from "react-native";

import { MONO_FONT, Text, type TextProps } from "@/components/ui";

const CODE_SPAN = /`([^`\n]+)`/;
const NO_BREAK_SPACE = "\u00A0";
const WORD_JOINER = "\u2060";

/** Text layout breaks a line at a space and after "/", "-", or ".". A command must stay whole. */
export function unbreakable(command: string): string {
  return command.replace(/ /g, NO_BREAK_SPACE).replace(/[/.-]/g, `$&${WORD_JOINER}`);
}

/**
 * The text of a provider or a computer. A command between backticks shows as inline code. Selectable
 * text keeps the exact command, because the joiners would go to the clipboard with it.
 */
export function ProviderMessage({
  children,
  ...props
}: Omit<TextProps, "children"> & { children: string }) {
  return (
    <Text {...props}>
      {children.split(CODE_SPAN).map((part, index) =>
        // Each odd part is what the pattern captured.
        index % 2 === 0 ? (
          part
        ) : (
          <NativeText key={index} className="bg-code-bg" style={{ fontFamily: MONO_FONT }}>
            {props.selectable ? part : unbreakable(part)}
          </NativeText>
        )
      )}
    </Text>
  );
}
