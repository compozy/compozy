#include "detector.h"
#include <ApplicationServices/ApplicationServices.h>

static CGEventRef observe(CGEventTapProxy proxy, CGEventType type,
                          CGEventRef event, void *context) {
  (void)proxy;
  (void)context;
  if (type == kCGEventTapDisabledByTimeout ||
      type == kCGEventTapDisabledByUserInput || !event)
    exit(1);

  // Hardware enters through the HID state. Posted events carry the sender PID.
  int64_t pid = CGEventGetIntegerValueField(event, kCGEventSourceUnixProcessID);
  int64_t state = CGEventGetIntegerValueField(event, kCGEventSourceStateID);
  // Quartz gives each private source a unique ID after creation.
  bool private_state = state != kCGEventSourceStateHIDSystemState &&
                       state != kCGEventSourceStateCombinedSessionState;
  report_input(type == kCGEventKeyDown || type == kCGEventKeyUp ||
                   type == kCGEventFlagsChanged,
               pid > 0 || private_state);
  return event;
}

int watch_input(void) {
  if (!CGPreflightListenEventAccess())
    return 2;
  CGEventMask mask = CGEventMaskBit(kCGEventKeyDown) |
                     CGEventMaskBit(kCGEventKeyUp) |
                     CGEventMaskBit(kCGEventFlagsChanged) |
                     CGEventMaskBit(kCGEventMouseMoved) |
                     CGEventMaskBit(kCGEventLeftMouseDown) |
                     CGEventMaskBit(kCGEventLeftMouseUp) |
                     CGEventMaskBit(kCGEventRightMouseDown) |
                     CGEventMaskBit(kCGEventRightMouseUp) |
                     CGEventMaskBit(kCGEventOtherMouseDown) |
                     CGEventMaskBit(kCGEventOtherMouseUp) |
                     CGEventMaskBit(kCGEventLeftMouseDragged) |
                     CGEventMaskBit(kCGEventRightMouseDragged) |
                     CGEventMaskBit(kCGEventOtherMouseDragged) |
                     CGEventMaskBit(kCGEventScrollWheel);
  CFMachPortRef tap =
      CGEventTapCreate(kCGSessionEventTap, kCGHeadInsertEventTap,
                       kCGEventTapOptionListenOnly, mask, observe, NULL);
  if (!tap)
    return 2;
  CFRunLoopSourceRef source = CFMachPortCreateRunLoopSource(NULL, tap, 0);
  if (!source)
    return 1;
  CFRunLoopAddSource(CFRunLoopGetCurrent(), source, kCFRunLoopCommonModes);
  CGEventTapEnable(tap, true);
  if (!CGEventTapIsEnabled(tap))
    return 1;
  puts("ready");
  CFRunLoopRun();
  return 1;
}
