#include "detector.h"
#include <X11/Xatom.h>
#include <X11/Xlib.h>
#include <X11/extensions/XInput2.h>
#include <string.h>

// XI2 reports the slave sourceid for raw events. The master also handles real
// input.
static bool xtest_source(Display *display, int source, Atom property) {
  Atom type;
  int format;
  unsigned long count, remaining;
  unsigned char *value = NULL;
  if (XIGetProperty(display, source, property, 0, 1, False, XA_INTEGER, &type,
                    &format, &count, &remaining, &value) != Success)
    exit(1);
  bool xtest = type == XA_INTEGER && format == 8 && count == 1 && value[0] == 1;
  XFree(value);
  return xtest;
}

int watch_input(void) {
  const char *session = getenv("XDG_SESSION_TYPE");
  if (getenv("WAYLAND_DISPLAY") || (session && strcmp(session, "x11") != 0))
    return 2;
  Display *display = XOpenDisplay(NULL);
  int opcode, event, error, major = 2, minor = 1;
  if (!display ||
      !XQueryExtension(display, "XInputExtension", &opcode, &event, &error) ||
      XIQueryVersion(display, &major, &minor) != Success ||
      (major == 2 && minor < 1))
    return 2;
  unsigned char raw[XIMaskLen(XI_RawMotion)] = {0};
  unsigned char devices[XIMaskLen(XI_HierarchyChanged)] = {0};
  XISetMask(raw, XI_RawKeyPress);
  XISetMask(raw, XI_RawKeyRelease);
  XISetMask(raw, XI_RawButtonPress);
  XISetMask(raw, XI_RawButtonRelease);
  XISetMask(raw, XI_RawMotion);
  XISetMask(devices, XI_HierarchyChanged);
  XIEventMask masks[] = {{XIAllMasterDevices, sizeof(raw), raw},
                         {XIAllDevices, sizeof(devices), devices}};
  if (XISelectEvents(display, DefaultRootWindow(display), masks, 2) != Success)
    return 2;
  Atom property = XInternAtom(display, "XTEST Device", True);
  if (property == None)
    return 2;
  int count;
  XIDeviceInfo *list = XIQueryDevice(display, XIAllDevices, &count);
  if (!list)
    return 2;
  // X11 device IDs are 16-bit. Ignore unknown devices only by failing closed.
  static bool synthetic[65536];
  for (int i = 0; i < count; i++) {
    int id = list[i].deviceid;
    if (id < 0 || id > 65535)
      return 2;
    if (list[i].use == XISlaveKeyboard || list[i].use == XISlavePointer)
      synthetic[id] = xtest_source(display, id, property);
  }
  XIFreeDeviceInfo(list);
  XSync(display, False);
  puts("ready");
  for (;;) {
    XEvent input;
    XNextEvent(display, &input);
    if (input.type != GenericEvent || input.xcookie.extension != opcode)
      continue;
    // Invalidate the cache before an ID can refer to another device.
    if (input.xcookie.evtype == XI_HierarchyChanged ||
        !XGetEventData(display, &input.xcookie))
      return 1;
    XIRawEvent *data = input.xcookie.data;
    if (data->sourceid <= 0 || data->sourceid > 65535)
      return 1;
    report_input(data->evtype == XI_RawKeyPress ||
                     data->evtype == XI_RawKeyRelease,
                 synthetic[data->sourceid]);
    XFreeEventData(display, &input.xcookie);
  }
}
