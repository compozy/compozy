import { Text, type TextProps } from "@/components/ui";

/** A character that no localized text has. */
const MARK = "\u0001";

/** A sentence with a stronger name in it. `children` builds the sentence around the marked name. */
export function TextWithName({
  children,
  ...props
}: Omit<TextProps, "children"> & { children: (mark: (name: string) => string) => string }) {
  const sentence = children(name => `${MARK}${name}${MARK}`);
  return (
    <Text accessibilityLabel={sentence.replaceAll(MARK, "")} {...props}>
      {sentence.split(MARK).map((part, index) =>
        // The name is always between two marks.
        index % 2 === 1 ? (
          <Text key={index} variant={props.variant} tone="strong" weight="semibold">
            {part}
          </Text>
        ) : (
          part
        )
      )}
    </Text>
  );
}
