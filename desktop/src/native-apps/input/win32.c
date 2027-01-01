#include "detector.h"
#include <windows.h>

// Windows can silently remove a hook that waits on a slow pipe. Keep all I/O
// on another thread. A full queue stops the observer instead of losing input.
static HANDLE samples;
static volatile LONG pending;

static void enqueue(bool keyboard, bool synthetic) {
  if (InterlockedIncrement(&pending) > 1024 ||
      !PostQueuedCompletionStatus(samples, keyboard, synthetic, NULL))
    _Exit(1);
}

static DWORD WINAPI writer(void *unused) {
  (void)unused;
  for (;;) {
    DWORD keyboard;
    ULONG_PTR synthetic;
    OVERLAPPED *overlapped;
    if (!GetQueuedCompletionStatus(samples, &keyboard, &synthetic, &overlapped,
                                   INFINITE))
      _Exit(1);
    report_input(keyboard != 0, synthetic != 0);
    InterlockedDecrement(&pending);
  }
}

static LRESULT CALLBACK keyboard(int code, WPARAM message, LPARAM data) {
  if (code == HC_ACTION) {
    const KBDLLHOOKSTRUCT *key = (const KBDLLHOOKSTRUCT *)data;
    enqueue(true, (key->flags & LLKHF_INJECTED) != 0);
  }
  return CallNextHookEx(NULL, code, message, data);
}

static LRESULT CALLBACK mouse(int code, WPARAM message, LPARAM data) {
  if (code == HC_ACTION) {
    const MSLLHOOKSTRUCT *pointer = (const MSLLHOOKSTRUCT *)data;
    enqueue(false, (pointer->flags & LLMHF_INJECTED) != 0);
  }
  return CallNextHookEx(NULL, code, message, data);
}

int watch_input(void) {
  samples = CreateIoCompletionPort(INVALID_HANDLE_VALUE, NULL, 0, 1);
  if (!samples)
    return 1;
  HANDLE thread = CreateThread(NULL, 0, writer, NULL, 0, NULL);
  if (!thread)
    return 1;
  CloseHandle(thread);
  HMODULE module = GetModuleHandleW(NULL);
  HHOOK keys = SetWindowsHookExW(WH_KEYBOARD_LL, keyboard, module, 0);
  HHOOK pointer = SetWindowsHookExW(WH_MOUSE_LL, mouse, module, 0);
  if (!keys || !pointer)
    return 2;
  puts("ready");
  MSG msg;
  while (GetMessageW(&msg, NULL, 0, 0) > 0) {
    TranslateMessage(&msg);
    DispatchMessageW(&msg);
  }
  return 1;
}
