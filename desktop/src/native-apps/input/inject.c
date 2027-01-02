// SC-010 only. The package never contains this program.
#ifndef _WIN32
#define _DEFAULT_SOURCE
#endif
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#ifdef __APPLE__
// Exercise the same callback on a hosted Mac without TCC access.
#include "darwin.c"
#include <unistd.h>
static CGEventSourceRef source;
static bool local;
static CGPoint point;

static void setup(int argc, char **argv) {
  local = argc == 2 && strcmp(argv[1], "--quartz") == 0;
  if (!local && !CGPreflightPostEventAccess())
    exit(2);
  source = CGEventSourceCreate(kCGEventSourceStatePrivate);
  CGEventRef cursor = CGEventCreate(NULL);
  if (!source || !cursor)
    exit(1);
  point = CGEventGetLocation(cursor);
  CFRelease(cursor);
}

static void send_sample(int index) {
  CGEventRef event;
  if (index % 2 == 0) {
    // F18 down and up.
    event = CGEventCreateKeyboardEvent(source, 79, index % 4 == 0);
  } else {
    point.x += index % 4 == 1 ? 1 : -1;
    event = CGEventCreateMouseEvent(source, kCGEventMouseMoved, point,
                                    kCGMouseButtonLeft);
  }
  if (!event)
    exit(1);
  if (local)
    observe(NULL, CGEventGetType(event), event, NULL);
  else {
    CGEventPost(kCGHIDEventTap, event);
    usleep(15000);
  }
  CFRelease(event);
}
#elif defined(_WIN32)
#include <windows.h>
static void setup(int argc, char **argv) {
  (void)argc;
  (void)argv;
}

static void send_sample(int index) {
  INPUT event = {0};
  if (index % 2 == 0) {
    event.type = INPUT_KEYBOARD;
    event.ki.wVk = VK_F24;
    event.ki.dwFlags = index % 4 == 0 ? 0 : KEYEVENTF_KEYUP;
  } else {
    event.type = INPUT_MOUSE;
    event.mi.dx = index % 4 == 1 ? 1 : -1;
    event.mi.dwFlags = MOUSEEVENTF_MOVE | MOUSEEVENTF_MOVE_NOCOALESCE;
  }
  if (SendInput(1, &event, sizeof(event)) != 1)
    exit(1);
  Sleep(15);
}
#else
#include <X11/Xlib.h>
#include <X11/extensions/XTest.h>
#include <X11/keysym.h>
#include <unistd.h>
static Display *display;
static KeyCode key;

static void setup(int argc, char **argv) {
  (void)argc;
  (void)argv;
  display = XOpenDisplay(NULL);
  if (!display)
    exit(2);
  key = XKeysymToKeycode(display, XK_Shift_L);
  if (!key)
    exit(2);
}

static void send_sample(int index) {
  int ok = index % 2 == 0
               ? XTestFakeKeyEvent(display, key, index % 4 == 0, CurrentTime)
               : XTestFakeRelativeMotionEvent(display, index % 4 == 1 ? 1 : -1,
                                              0, CurrentTime);
  if (!ok)
    exit(1);
  XSync(display, False);
  usleep(15000);
}
#endif

int main(int argc, char **argv) {
  setup(argc, argv);
  for (int i = 0; i < 500; i++)
    send_sample(i);
  return 0;
}
