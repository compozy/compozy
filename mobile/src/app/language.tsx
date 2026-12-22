import { useRouter } from "expo-router";

import { LanguageSheet } from "@/features/language/language-sheet";

export default function LanguageRoute() {
  const router = useRouter();
  return <LanguageSheet onDone={() => router.back()} />;
}
