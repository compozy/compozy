// The detector also answers single, read-only queries from the desktop.
// Never print a path, a window title or a token.
#define _WIN32_WINNT 0x0A00
#include <windows.h>
#include <shellapi.h>
#include <wtsapi32.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <wchar.h>

static bool local_session(DWORD *session) {
  if (!ProcessIdToSessionId(GetCurrentProcessId(), session) || !*session ||
      *session != WTSGetActiveConsoleSessionId() ||
      GetSystemMetrics(SM_REMOTESESSION) || GetSystemMetrics(SM_REMOTECONTROL))
    return false;
  LPWSTR raw = NULL;
  DWORD bytes;
  if (!WTSQuerySessionInformationW(WTS_CURRENT_SERVER_HANDLE, *session,
                                   WTSClientProtocolType, &raw, &bytes))
    return false;
  bool local = bytes == sizeof(USHORT) && *(USHORT *)raw == 0;
  WTSFreeMemory(raw);
  return local;
}

static bool unlocked(DWORD session) {
  LPWSTR raw = NULL;
  DWORD bytes;
  if (!WTSQuerySessionInformationW(WTS_CURRENT_SERVER_HANDLE, session,
                                   WTSSessionInfoEx, &raw, &bytes))
    return false;
  WTSINFOEXW *info = (WTSINFOEXW *)raw;
  bool active = bytes >= sizeof(*info) && info->Level == 1 &&
                info->Data.WTSInfoExLevel1.SessionState == WTSActive &&
                info->Data.WTSInfoExLevel1.SessionFlags == WTS_SESSIONSTATE_UNLOCK;
  WTSFreeMemory(raw);
  if (!active)
    return false;
  HDESK input = OpenInputDesktop(0, FALSE, DESKTOP_READOBJECTS);
  if (!input)
    return false;
  WCHAR name[64];
  bool normal = GetUserObjectInformationW(input, UOI_NAME, name, sizeof(name),
                                          &bytes) &&
                !_wcsicmp(name, L"Default");
  CloseDesktop(input);
  return normal;
}

static bool integrity(HANDLE process, DWORD *level) {
  HANDLE token;
  if (!OpenProcessToken(process, TOKEN_QUERY, &token))
    return false;
  DWORD bytes;
  union {
    TOKEN_MANDATORY_LABEL label;
    BYTE storage[sizeof(TOKEN_MANDATORY_LABEL) + SECURITY_MAX_SID_SIZE];
  } data;
  bool ok = GetTokenInformation(token, TokenIntegrityLevel, &data, sizeof(data),
                                &bytes) != 0;
  CloseHandle(token);
  if (!ok || !IsValidSid(data.label.Label.Sid))
    return false;
  PSID sid = data.label.Label.Sid;
  BYTE n = *GetSidSubAuthorityCount(sid);
  if (!n)
    return false;
  *level = *GetSidSubAuthority(sid, n - 1);
  return true;
}

static const WCHAR *basename_of(const WCHAR *path) {
  const WCHAR *slash = wcsrchr(path, L'\\');
  return slash ? slash + 1 : path;
}

// A renamed browser or script host is not a new app. Refuse unknown images.
static bool original_name(const WCHAR *path) {
  DWORD unused, size = GetFileVersionInfoSizeW(path, &unused);
  if (!size || size > 1024 * 1024)
    return false;
  void *data = malloc(size);
  WORD *translation;
  UINT bytes;
  bool valid = false;
  if (data && GetFileVersionInfoW(path, 0, size, data) &&
      VerQueryValueW(data, L"\\VarFileInfo\\Translation", (void **)&translation,
                     &bytes) && bytes >= 4) {
    WCHAR key[96], *name;
    swprintf(key, 96, L"\\StringFileInfo\\%04x%04x\\OriginalFilename",
             translation[0], translation[1]);
    valid = VerQueryValueW(data, key, (void **)&name, &bytes) && bytes > 1 &&
            !_wcsicmp(name, basename_of(path));
  }
  free(data);
  return valid;
}

struct scan {
  const WCHAR *path;
  HWND window;
  DWORD session, level, pid;
  ULONGLONG start;
  bool matched;
};

static BOOL CALLBACK inspect(HWND window, LPARAM context) {
  struct scan *s = (struct scan *)context;
  if (!IsWindowVisible(window))
    return TRUE;
  DWORD pid = 0;
  if (!GetWindowThreadProcessId(window, &pid))
    return FALSE;
  HANDLE process = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid);
  WCHAR path[32768];
  DWORD length = 32768;
  bool known = process && QueryFullProcessImageNameW(process, 0, path, &length);
  if (!known) {
    if (process)
      CloseHandle(process);
    return FALSE;
  }
  const WCHAR *name = basename_of(path);
  bool safe = _wcsicmp(name, L"consent.exe") &&
              _wcsicmp(name, L"CredentialUIBroker.exe") &&
              _wcsicmp(name, L"LogonUI.exe") &&
              _wcsicmp(name, L"SecurityHealthHost.exe") &&
              _wcsicmp(name, L"UserAccountControlSettings.exe");
  if (safe && s->path && !_wcsicmp(path, s->path)) {
    DWORD level, session;
    FILETIME created, exit, kernel, user;
    safe = (!s->pid || s->pid == pid) && integrity(process, &level) &&
           level <= s->level && ProcessIdToSessionId(pid, &session) &&
           session == s->session &&
           GetProcessTimes(process, &created, &exit, &kernel, &user);
    if (safe) {
      s->pid = pid;
      s->start = ((ULONGLONG)created.dwHighDateTime << 32) | created.dwLowDateTime;
      if (!s->window || s->window == window)
        s->matched = true;
    }
  }
  CloseHandle(process);
  return safe;
}

#ifdef COMPOZY_PROOF
// The synthetic job uses a real HWND and a separate process handle.
// It does not need an interactive console or a UAC prompt.
static int proof(void) {
  WCHAR path[32768];
  DWORD length = 32768;
  struct scan s = {0};
  if (!QueryFullProcessImageNameW(GetCurrentProcess(), 0, path, &length) ||
      !ProcessIdToSessionId(GetCurrentProcessId(), &s.session) ||
      !integrity(GetCurrentProcess(), &s.level) || !s.level)
    return 1;
  s.path = path;
  HWND window = CreateWindowExW(WS_EX_NOACTIVATE, L"STATIC", L"", WS_VISIBLE,
                                0, 0, 1, 1, NULL, NULL, GetModuleHandleW(NULL), NULL);
  if (!window)
    return 1;
  s.window = window;
  bool ok = inspect(window, (LPARAM)&s) && s.pid == GetCurrentProcessId() &&
            s.matched && s.start;
  s.window = (HWND)(uintptr_t)1;
  s.matched = false;
  ok = ok && inspect(window, (LPARAM)&s) && !s.matched;
  s.level--;
  ok = ok && !inspect(window, (LPARAM)&s);
  DestroyWindow(window);
  return ok ? 0 : 1;
}

#endif

int guard_desktop(void) {
  int argc;
  LPWSTR *argv = CommandLineToArgvW(GetCommandLineW(), &argc);
  struct scan s = {0};
#ifdef COMPOZY_PROOF
  if (argv && argc == 2 && !wcscmp(argv[1], L"--proof"))
    return proof();
#endif
  if (!argv || argc < 2 || argc > 4 || wcscmp(argv[1], L"--guard"))
    return 1;
  if (!local_session(&s.session))
    return puts("remote_session") < 0;
  bool launch = argc == 4 && !wcscmp(argv[3], L"launch");
  if (argc > 2) {
    s.path = argv[2];
    if (!original_name(s.path))
      return puts("native_app_not_allowed") < 0;
  }
  if (argc == 4 && !launch) {
    s.window = (HWND)(uintptr_t)wcstoull(argv[3], NULL, 10);
    if (!s.window)
      return 1;
  }
  if (!integrity(GetCurrentProcess(), &s.level) ||
      !EnumWindows(inspect, (LPARAM)&s) || !unlocked(s.session) ||
      (s.path && !launch && (!s.matched || !s.start)))
    return puts("stale_target") < 0;
  if (!s.path || launch)
    return puts("ready") < 0;
  return printf("%lu %llu\n", s.pid, s.start) < 0;
}
