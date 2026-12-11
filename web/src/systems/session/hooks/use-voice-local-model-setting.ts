import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { removeVoiceLocalModel, type VoiceLocalModel } from "../adapters/session-voice-api";
import { voiceLocalModelOptions } from "../lib/session-voice-query-options";

export interface VoiceLocalModelSetting {
  model?: VoiceLocalModel;
  remove: () => void;
  removing: boolean;
  /** Why the last removal failed; the model stays listed so the operator can try again. */
  removeError?: string;
}

/** The on-device dictation model as the settings page shows it, with a way to free its disk space. */
export function useVoiceLocalModelSetting(): VoiceLocalModelSetting {
  const queryClient = useQueryClient();
  const model = useQuery(voiceLocalModelOptions(false));
  const removal = useMutation({
    mutationFn: removeVoiceLocalModel,
    onSuccess: next => queryClient.setQueryData(voiceLocalModelOptions(false).queryKey, next),
  });
  return {
    model: model.data,
    remove: () => removal.mutate(),
    removing: removal.isPending,
    removeError: removal.error?.message,
  };
}
