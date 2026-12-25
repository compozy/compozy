import { Image, type ImageProps } from "expo-image";

const FILL = { width: "100%", height: "100%" } as const;

/**
 * An image of a session or of a prompt. It fills its parent. `expo-image` writes to an unencrypted
 * disk cache by default, and the phone keeps no session content there (Business Rule 35).
 */
export function SessionImage(props: Omit<ImageProps, "cachePolicy" | "style">) {
  return <Image {...props} style={FILL} cachePolicy="none" />;
}
