// Read the X server's client identity. Never authorize a client-supplied PID.
#define _GNU_SOURCE
#include <sys/types.h>
#include <sys/stat.h>
#include <unistd.h>
#include <limits.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <X11/Xatom.h>
#include <X11/Xlib.h>
#include <X11/Xutil.h>
#include <X11/extensions/XRes.h>

static pid_t owner(Display *display, Window window) {
  XResClientIdSpec spec = {.client = window, .mask = XRES_CLIENT_ID_PID_MASK};
  XResClientIdValue *values = NULL;
  long count = 0;
  if (!window || XResQueryClientIds(display, 1, &spec, &count, &values) != Success)
    return -1;
  pid_t pid = count == 1 && values[0].spec.client != 0
                  ? XResGetClientPid(values)
                  : -1;
  XResClientIdsDestroy(count, values);
  return pid;
}

static unsigned long long start_time(pid_t pid) {
  char path[64], line[4096];
  snprintf(path, sizeof(path), "/proc/%d/stat", pid);
  FILE *file = fopen(path, "r");
  if (!file)
    return 0;
  bool ok = fgets(line, sizeof(line), file) != NULL;
  fclose(file);
  // The process name may contain spaces or parentheses. Field 22 is in ticks.
  char *end = ok ? strrchr(line, ')') : NULL;
  if (!end)
    return 0;
  char *rest = NULL;
  for (int field = 3; field <= 22; ++field) {
    char *item = strtok_r(field == 3 ? end + 1 : NULL, " ", &rest);
    if (!item)
      return 0;
    if (field == 22)
      return strtoull(item, NULL, 10);
  }
  return 0;
}

static bool image(pid_t pid, char path[PATH_MAX]) {
  char link[64];
  snprintf(link, sizeof(link), "/proc/%d/exe", pid);
  ssize_t size = readlink(link, path, PATH_MAX);
  if (size <= 0 || size >= PATH_MAX)
    return false;
  path[size] = '\0';
  return true;
}

static bool same_user(pid_t pid) {
  char path[64];
  snprintf(path, sizeof(path), "/proc/%d", pid);
  struct stat info;
  return !stat(path, &info) && info.st_uid == getuid() && getuid() != 0;
}

static bool security(const char *name) {
  static const char *terms[] = {
    "polkit", "policykit", "askpass", "pinentry", "gcr-prompter",
    "keyring", "kwallet", "kscreenlocker", "screensaver", "xlock",
    "i3lock", "light-locker", "xsecurelock", "gksu", "kdesu", NULL
  };
  for (int i = 0; terms[i]; ++i)
    if (name && strcasestr(name, terms[i]))
      return true;
  return false;
}

struct target {
  const char *path;
  Window expected;
  pid_t pid;
  unsigned long long start;
  bool matched;
};

static bool inspect(Display *display, Window window, struct target *target) {
  XWindowAttributes attrs;
  if (!XGetWindowAttributes(display, window, &attrs))
    return false;
  if (attrs.map_state != IsViewable)
    return true;
  pid_t pid = owner(display, window);
  char path[PATH_MAX];
  if (pid <= 0 || !image(pid, path) || security(path))
    return false;
  XClassHint hint = {0};
  if (XGetClassHint(display, window, &hint)) {
    bool prompt = security(hint.res_class) || security(hint.res_name);
    XFree(hint.res_class);
    XFree(hint.res_name);
    if (prompt)
      return false;
  }
  if (!target->path || strcmp(target->path, path))
    return true;
  if (!same_user(pid) || (target->pid && target->pid != pid))
    return false;
  target->pid = pid;
  target->start = start_time(pid);
  if (!target->expected || target->expected == window)
    target->matched = true;
  return target->start && owner(display, window) == pid &&
         image(pid, path) && !strcmp(target->path, path) &&
         start_time(pid) == target->start;
}

// Check the actual window manager even when the session omits its desktop name.
static bool visible_prompts(Display *display) {
  Atom atom = XInternAtom(display, "_NET_SUPPORTING_WM_CHECK", True), type;
  int format;
  unsigned long count, remaining;
  unsigned char *data = NULL;
  if (!atom || XGetWindowProperty(display, DefaultRootWindow(display), atom,
                                 0, 1, False, XA_WINDOW, &type, &format,
                                 &count, &remaining, &data) != Success)
    return false;
  char path[PATH_MAX];
  bool known = type == XA_WINDOW && format == 32 && count == 1 && !remaining &&
               image(owner(display, *(Window *)data), path);
  XFree(data);
  return known && !strcasestr(path, "gnome-shell") &&
         !strcasestr(path, "cinnamon");
}

static bool scan(Display *display, struct target *target) {
  Atom atom = XInternAtom(display, "_NET_CLIENT_LIST", True), type;
  int format;
  unsigned long count, remaining;
  unsigned char *data = NULL;
  if (!atom || XGetWindowProperty(display, DefaultRootWindow(display), atom,
                                 0, 4096, False, XA_WINDOW, &type, &format,
                                 &count, &remaining, &data) != Success)
    return false;
  bool safe = type == XA_WINDOW && format == 32 && !remaining;
  for (unsigned long i = 0; safe && i < count; ++i)
    safe = inspect(display, ((Window *)data)[i], target);
  XFree(data);
  return safe;
}

static bool local_server(Display *display) {
  int major, minor, opcode, event, error;
  if (XQueryExtension(display, "XWAYLAND", &opcode, &event, &error) ||
      !XResQueryVersion(display, &major, &minor) ||
      major < 1 || (major == 1 && minor < 2))
    return false;
  Window probe = XCreateSimpleWindow(display, DefaultRootWindow(display),
                                      0, 0, 1, 1, 0, 0, 0);
  bool local = owner(display, probe) == getpid();
  XDestroyWindow(display, probe);
  return local;
}

#ifdef COMPOZY_PROOF
static int proof(Display *display) {
  Window window = XCreateSimpleWindow(display, DefaultRootWindow(display),
                                       0, 0, 1, 1, 0, 0, 0);
  unsigned long fake = getpid() + 1;
  XChangeProperty(display, window, XInternAtom(display, "_NET_WM_PID", False),
                  XA_CARDINAL, 32, PropModeReplace, (unsigned char *)&fake, 1);
  XMapWindow(display, window);
  XSync(display, False);
  char path[PATH_MAX];
  struct target target = {.path = path, .expected = window};
  bool ok = image(getpid(), path) && inspect(display, window, &target) &&
            target.matched && target.pid == getpid() && target.start;
  target.matched = false;
  target.expected = window + 1;
  ok = ok && inspect(display, window, &target) && !target.matched;
  XClassHint hint = {.res_name = "polkit-agent", .res_class = "Prompt"};
  XSetClassHint(display, window, &hint);
  ok = ok && !inspect(display, window, &target);
  XDestroyWindow(display, window);
  return ok ? 0 : 1;
}
#endif

int guard_x11(int argc, char **argv) {
  Display *display = XOpenDisplay(NULL);
#ifdef COMPOZY_PROOF
  if (argc == 2 && !strcmp(argv[1], "--proof"))
    return display && local_server(display) ? proof(display) : 1;
#endif
  if (!display || !local_server(display) || !visible_prompts(display))
    return puts("unsupported_platform") < 0;
  if (argc < 2 || argc > 4 || strcmp(argv[1], "--guard"))
    return 1;
  bool launch = argc == 4 && !strcmp(argv[3], "launch");
  struct target target = {.path = argc > 2 ? argv[2] : NULL};
  if (argc == 4 && !launch) {
    target.expected = strtoul(argv[3], NULL, 10);
    if (!target.expected)
      return 1;
  }
  if (!scan(display, &target) || (target.path && !launch && !target.matched))
    return puts("stale_target") < 0;
  if (!target.path || launch)
    return puts("ready") < 0;
  return printf("%d %llu\n", target.pid, target.start) < 0;
}
