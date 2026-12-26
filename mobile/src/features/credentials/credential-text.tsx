import { Text, type TextProps } from "@/components/ui";

/** A character that no localized text has. */
const MARK = "\u0001";

/** A sentence with at most one stronger name in it. `children` builds it around the marked name. */
export function TextWithName({
  children,
  ...props
}: Omit<TextProps, "children"> & { children: (mark: (name: string) => string) => string }) {
  const sentence = children(text => `${MARK}${text}${MARK}`);
  const [before, name, after] = sentence.split(MARK);
  return (
    <Text accessibilityLabel={sentence.replaceAll(MARK, "")} {...props}>
      {before}
      {name !== undefined && (
        <Text variant={props.variant} tone="strong" weight="semibold">
          {name}
        </Text>
      )}
      {after}
    </Text>
  );
}
