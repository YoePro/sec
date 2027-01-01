#include <pthread.h>

extern int sec_entry(void);

enum { Threads = 4 };

static void *work(void *unused) {
  (void)unused;
  sec_entry();
  return 0;
}

int main(void) {
  pthread_t threads[Threads];
  for (int i = 0; i < Threads; i++)
    if (pthread_create(&threads[i], 0, work, 0))
      return 4;
  for (int i = 0; i < Threads; i++)
    pthread_join(threads[i], 0);
  return sec_entry();
}
