import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { View } from "react-native";

import { Button, Sheet, TextField } from "@/components/ui";

/** The limit of the computer for a session name. */
const NAME_LIMIT = 64;

export interface SessionRenameSheetProps {
  /** The name now. Empty while the session has none. */
  name: string;
  busy?: boolean;
  /** Why the last try failed. */
  error?: string | null;
  onRename(name: string): void;
}

export function SessionRenameSheet({
  name,
  busy = false,
  error = null,
  onRename,
}: SessionRenameSheetProps) {
  const locale = useLocale();
  // react-doctor-disable-next-line react-doctor/no-derived-useState -- The name now is only the start of the draft. A new name from the computer must not replace what the user types.
  const [text, setText] = useState(name);
  const [edited, setEdited] = useState(false);
  const next = text.trim();
  const tooLong = Array.from(next).length > NAME_LIMIT;
  const invalid = tooLong
    ? m.mobile_list_use_fewer_characters({ count: NAME_LIMIT }, { locale })
    : edited && next === ""
      ? m.mobile_list_enter_session_name({}, { locale })
      : null;
  const ready = next !== "" && !tooLong && !busy;
  const rename = () => {
    if (ready) onRename(next);
  };
  return (
    <Sheet
      title={m.mobile_list_rename_session({}, { locale })}
      footer={
        <Button
          label={m.mobile_list_rename_session({}, { locale })}
          size="lg"
          loading={busy}
          disabled={!ready && !busy}
          onPress={rename}
        />
      }
    >
      <View className="px-4 pb-2">
        <TextField
          label={m.mobile_list_name({}, { locale })}
          value={text}
          error={invalid ?? error}
          disabled={busy}
          autoFocus
          selectTextOnFocus
          returnKeyType="done"
          submitBehavior="submit"
          onChangeText={value => {
            setText(value);
            setEdited(true);
          }}
          onSubmitEditing={rename}
        />
      </View>
    </Sheet>
  );
}
