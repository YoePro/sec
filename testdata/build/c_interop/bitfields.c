// The C side of bitfields.sec.
#include <stdbool.h>
struct Flags { unsigned enabled : 1; unsigned mode : 3; unsigned : 4; int level : 5; };
struct Mixed { unsigned char lead; unsigned low : 5; bool on : 1; long long wide : 40; unsigned : 0; unsigned short next : 9; unsigned char tail; };
struct Large { unsigned long long first : 33; unsigned long long whole : 64; double real; };
#pragma pack(push, 1)
struct Tight { unsigned char lead; unsigned a : 13; unsigned b : 12; int tail; };
#pragma pack(pop)
union Word { unsigned nibble : 4; int low : 6; unsigned whole; };
struct Real { float value; unsigned kind : 2; };
struct Flags FlagsNext(struct Flags f) { f.enabled++; f.mode++; f.level--; return f; }
struct Mixed MixedNext(struct Mixed m) { m.lead++; m.low++; m.on = !m.on; m.wide++; m.next++; m.tail++; return m; }
struct Large LargeNext(struct Large l) { l.first++; l.whole++; l.real *= 2; return l; }
struct Tight TightNext(struct Tight t) { t.lead++; t.a++; t.b++; t.tail++; return t; }
union Word WordNext(union Word w) { w.whole &= 15; w.nibble++; return w; }
struct Real RealNext(struct Real r) { r.value *= 2; r.kind++; return r; }
void MixedSet(struct Mixed *m) { m->low = 1; m->on = false; m->wide = -2; m->next = 3; }
int Check(struct Flags *f, struct Mixed *m, struct Tight *t) {
  return f->enabled != 0 || f->mode != 6 || f->level != -1 || m->lead != 201 || m->low != 1 || !m->on || m->wide != 77 || m->next != 300 || m->tail != 10 ||
         t->a != 8191 || t->b != 4095 || t->tail != -6;
}
int Sizes(unsigned long f, unsigned long m, unsigned long l, unsigned long t, unsigned long w, unsigned long r) {
  return f != sizeof(struct Flags) || m != sizeof(struct Mixed) || l != sizeof(struct Large) || t != sizeof(struct Tight) || w != sizeof(union Word) || r != sizeof(struct Real);
}
int sec_entry(void);
int main(void) { return sec_entry(); }
