// The only synchronization between the tested stores/loads is in Sec.
// The barriers bracket each round, publishing reset and then both observations.
#define _XOPEN_SOURCE 700
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>

extern int sec_entry(void);
enum { Rounds = 10000 };
static pthread_barrier_t start, finish;
static int observed[2];

static void *worker(void *argument) {
  intptr_t index = (intptr_t)argument;
  for (int round = 0; round < Rounds; ++round) {
    pthread_barrier_wait(&start);
    observed[index] = sec_entry();
    pthread_barrier_wait(&finish);
  }
  return 0;
}

int main(void) {
  pthread_t threads[2];
  if (pthread_barrier_init(&start, 0, 3) || pthread_barrier_init(&finish, 0, 3))
    return 90;
  for (intptr_t index = 0; index < 2; ++index)
    if (pthread_create(&threads[index], 0, worker, (void *)index))
      return 91;
  int forbidden = 0;
  for (int round = 0; round < Rounds; ++round) {
    if (sec_entry() != 42)
      return 92;
    pthread_barrier_wait(&start);
    pthread_barrier_wait(&finish);
    if ((observed[0] != 0 && observed[0] != 1) ||
        (observed[1] != 0 && observed[1] != 1))
      return 93;
    if (observed[0] == 0 && observed[1] == 0) {
      fprintf(stderr, "forbidden (0,0), round %d (%s)\n", round,
              round % 2 ? "SeqCst fences" : "SeqCst accesses");
      forbidden = 1;
    }
  }
  for (int index = 0; index < 2; ++index)
    if (pthread_join(threads[index], 0))
      return 94;
  pthread_barrier_destroy(&start);
  pthread_barrier_destroy(&finish);
  return forbidden ? 95 : 42;
}
