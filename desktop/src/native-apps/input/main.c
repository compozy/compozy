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

int main(void) {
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
