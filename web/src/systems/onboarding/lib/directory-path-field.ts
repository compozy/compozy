import * as m from "@compozy/i18n/messages/onboarding";
import { OnboardingApiError } from "../adapters/onboarding-api";
import type { FSBrowseResponse } from "../types";
import {
  isAbsolutePath,
  isWindowsPath,
  normalizeDirectoryPath,
  suggestionValue,
} from "./directory-path";

/** `incomplete`: the text is a place to browse from (`~/`), not yet a choice. */
export type DirectoryPathStatus = "empty" | "incomplete" | "checking" | "invalid" | "valid";

export const DIRECTORY_PATH_COPY = {
  get relative() {
    return m.onboarding_use_an_absolute_path_like_code_app();
  },
  get missing() {
    return m.onboarding_no_folder_at_this_path();
  },
  get notDirectory() {
    return m.onboarding_this_path_is_a_file_not_a_folder();
  },
  get unreadable() {
    return m.onboarding_this_folder_cant_be_read_check_its_permissions();
  },
  get alreadyProject() {
    return m.onboarding_this_folder_is_already_a_project();
  },
  get home() {
    return m.onboarding_your_home_folder_cant_be_a_project_choose();
  },
  get homeUnavailable() {
    return m.onboarding_couldnt_read_your_home_folder_use_a_full();
  },
  get browseFailed() {
    return m.onboarding_couldnt_open_the_folder_dialog();
  },
} as const;

type FSEntry = FSBrowseResponse["entries"][number];

/** Folders under the listed directory whose name continues what was typed. */
export function directorySuggestions({
  entries,
  prefix,
  typed,
  windows,
  limit,
}: {
  entries: readonly FSEntry[] | undefined;
  prefix: string;
  typed: string;
  /** Whether the typed text is a Windows-style path once expanded. */
  windows: boolean;
  limit: number;
}) {
  const match = prefix.toLowerCase();
  return (entries ?? [])
    .filter(entry => {
      const name = entry.name.toLowerCase();
      // The folder already typed in full is not a completion; `/` drills into it.
      // Case-sensitive filesystems can hold `Code` beside `code`, so only an exact name is excluded.
      return entry.is_dir && name.startsWith(match) && entry.name !== prefix;
    })
    .slice(0, limit)
    .map(entry => ({ value: suggestionValue(typed, entry.name, windows), label: entry.name }));
}

function browseErrorMessage(error: unknown): string {
  if (error instanceof OnboardingApiError) {
    if (error.status === 404) return DIRECTORY_PATH_COPY.missing;
    if (error.status === 400) return DIRECTORY_PATH_COPY.notDirectory;
    if (error.status === 403) return DIRECTORY_PATH_COPY.unreadable;
  }
  return error instanceof Error && error.message.trim() !== ""
    ? error.message
    : DIRECTORY_PATH_COPY.missing;
}

function judgeListedFolder(
  typed: string,
  candidate: string,
  resolved: string,
  home: string | null,
  isProject: (path: string) => boolean
): { status: DirectoryPathStatus; message: string | null } {
  if (home !== null && (candidate === normalizeDirectoryPath(home) || resolved === home)) {
    // `~/` is where browsing starts; only `~` itself reads as choosing home.
    const trailingSeparator = isWindowsPath(home) ? /[\\/]$/ : /\/$/;
    return trailingSeparator.test(typed)
      ? { status: "incomplete", message: null }
      : { status: "invalid", message: DIRECTORY_PATH_COPY.home };
  }
  if (isProject(candidate) || isProject(resolved)) {
    return { status: "invalid", message: DIRECTORY_PATH_COPY.alreadyProject };
  }
  return { status: "valid", message: null };
}

/**
 * Judges the typed folder. `validation` is the daemon's listing of the settled
 * candidate, or `null` while typing has not paused yet.
 */
export function judgeDirectoryPath({
  typed,
  expanded,
  candidate,
  home,
  homeUnavailable,
  validation,
  isProject,
}: {
  typed: string;
  expanded: string;
  candidate: string;
  home: string | null;
  /** The daemon's home listing failed, so `~` cannot be expanded. */
  homeUnavailable: boolean;
  validation: { error: unknown; resolved: string | null } | null;
  isProject: (path: string) => boolean;
}): { status: DirectoryPathStatus; message: string | null } {
  if (typed === "") return { status: "empty", message: null };
  if (!isAbsolutePath(expanded)) {
    if (typed.startsWith("~") && home === null) {
      // `~` waits for the daemon's home, unless reading it failed.
      return homeUnavailable
        ? { status: "invalid", message: DIRECTORY_PATH_COPY.homeUnavailable }
        : { status: "checking", message: null };
    }
    return { status: "invalid", message: DIRECTORY_PATH_COPY.relative };
  }
  if (validation?.error)
    return { status: "invalid", message: browseErrorMessage(validation.error) };
  if (validation?.resolved) {
    return judgeListedFolder(typed, candidate, validation.resolved, home, isProject);
  }
  return { status: "checking", message: null };
}
