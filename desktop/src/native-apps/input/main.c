#include "detector.h"

#ifdef _WIN32
#include <windows.h>
static DWORD WINAPI parent_pipe(void *unused)
#else
#include <pthread.h>
static void *parent_pipe(void *unused)
#endif
{
  (void)unused;
  // The desktop owns stdin. Terminate on EOF even if it crashed.
  (void)getchar();
  _Exit(0);
}

#ifdef _WIN32
int guard_desktop(void);
#elif defined(__linux__)
int guard_x11(int argc, char **argv);
#endif

int main(int argc, char **argv) {
#ifdef _WIN32
  if (argc > 1)
    return guard_desktop();
#elif defined(__linux__)
  if (argc > 1)
    return guard_x11(argc, argv);
#endif
  (void)argv;
  if (argc != 1)
    return 1;
  setvbuf(stdout, NULL, _IONBF, 0);
#ifdef _WIN32
  HANDLE thread = CreateThread(NULL, 0, parent_pipe, NULL, 0, NULL);
  if (!thread)
    return 1;
  CloseHandle(thread);
#else
  pthread_t thread;
  if (pthread_create(&thread, NULL, parent_pipe, NULL))
    return 1;
  pthread_detach(thread);
#endif
  return watch_input();
}
