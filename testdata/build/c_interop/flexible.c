// The C side of flexible.sec.
#include <stdlib.h>
struct Packet { unsigned length; unsigned char kind; unsigned char data[]; };
struct Samples { unsigned char count; unsigned ready : 1; double values[]; };
struct Point { int x, y; };
struct Path { int count; struct Point points[]; };
struct Packet *PacketNew(unsigned length) {
  struct Packet *p = calloc(1, sizeof *p + length);
  p->length = length; p->kind = 7;
  for (unsigned i = 0; i < length; i++) p->data[i] = 100 + i;
  return p;
}
struct Samples *SamplesNew(unsigned char count) {
  struct Samples *s = calloc(1, sizeof *s + count * sizeof(double));
  s->count = count; s->ready = 1;
  for (int i = 0; i < count; i++) s->values[i] = i + 0.5;
  return s;
}
struct Path *PathNew(int count) {
  struct Path *p = calloc(1, sizeof *p + count * sizeof(struct Point));
  p->count = count; p->points[0].x = 1;
  return p;
}
int PacketCheck(struct Packet *p) {
  for (unsigned i = 0; i < p->length; i++) if (p->data[i] != 10 + i) return 1;
  return p->kind != 7;
}
int PathSum(struct Path *p) { int sum = 0; for (int i = 0; i < p->count; i++) sum += p->points[i].x + p->points[i].y; return sum; }
void Release(void *p) { free(p); }
int Sizes(unsigned long p, unsigned long s, unsigned long q) { return p != sizeof(struct Packet) || s != sizeof(struct Samples) || q != sizeof(struct Path); }
int sec_entry(void);
int main(void) { return sec_entry(); }
