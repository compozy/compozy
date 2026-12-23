import type { ReactNode } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { FilesAddToChatContext } from "@/systems/files";

import { FilesChatSessionDialog } from "./files-chat-session-dialog";
import { useFilesAddToChat } from "./hooks/use-files-add-to-chat";

/** Gives one Files window its Add to chat, and the choice of a session when none is at hand. */
export function FilesAddToChatProvider({
  windowId,
  workspaceId,
  computerId,
  children,
}: {
  windowId: string;
  workspaceId: string;
  computerId: ComputerId;
  children: ReactNode;
}) {
  const chat = useFilesAddToChat(windowId, workspaceId, computerId);
  return (
    <FilesAddToChatContext value={chat.add}>
      {children}
      <FilesChatSessionDialog
        reference={chat.choosing}
        computerId={computerId}
        onChoose={chat.choose}
        onCreated={chat.addToCreated}
        onClose={chat.cancel}
      />
    </FilesAddToChatContext>
  );
}
