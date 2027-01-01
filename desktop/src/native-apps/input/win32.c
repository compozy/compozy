#include "detector.h"
#include <windows.h>

static LRESULT CALLBACK keyboard(int code, WPARAM message, LPARAM data) {
  if (code == HC_ACTION) {
    const KBDLLHOOKSTRUCT *key = (const KBDLLHOOKSTRUCT *)data;
    report_input(true, (key->flags & LLKHF_INJECTED) != 0);
  }
  return CallNextHookEx(NULL, code, message, data);
}

static LRESULT CALLBACK mouse(int code, WPARAM message, LPARAM data) {
  if (code == HC_ACTION) {
    const MSLLHOOKSTRUCT *pointer = (const MSLLHOOKSTRUCT *)data;
    report_input(false, (pointer->flags & LLMHF_INJECTED) != 0);
  }
  return CallNextHookEx(NULL, code, message, data);
}

int watch_input(void) {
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
