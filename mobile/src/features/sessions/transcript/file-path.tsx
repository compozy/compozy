import { Text } from "@/components/ui";

/** A path in code type: the directory is quiet, and the file name leads. A long path loses its start. */
export function FilePath({ path, className }: { path: string; className?: string }) {
  const cut = path.lastIndexOf("/") + 1;
  return (
    <Text
      variant="mono"
      tone="muted"
      numberOfLines={1}
      ellipsizeMode="head"
      className={className}
      accessibilityLabel={path}
    >
      {path.slice(0, cut)}
      <Text variant="mono">{path.slice(cut)}</Text>
    </Text>
  );
}
