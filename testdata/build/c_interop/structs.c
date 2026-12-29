// The C side of structs.sec.
#include <stdbool.h>
struct Point { int x; double y; };
struct __attribute__((packed)) Bytes { unsigned char tag; int value; unsigned char end; };
struct __attribute__((aligned(32))) Aligned { int a; };
struct Pixel { float r, g, b; };
struct Nested { char tag; struct Point at; short grid[5]; struct Pixel tail; };
struct Flags { bool on; double level; };
struct Session { int count; };
struct Handler { double (*run)(struct Point, struct Session *); struct Session *session; };
struct Point PointMove(struct Point p, int by) { p.x += by; p.y += by; return p; }
struct Bytes BytesNext(struct Bytes b) { b.tag++; b.value++; b.end++; return b; }
struct Aligned AlignedNext(struct Aligned a) { a.a += ((unsigned long)&a % 32) == 0; return a; }
struct Pixel PixelTurn(struct Pixel p) { return (struct Pixel){p.g, p.b, p.r}; }
static double sum(const struct Nested *n) {
	double r = n->tag + n->at.x + n->at.y + n->tail.r + n->tail.g + n->tail.b;
	for (int i = 0; i < 5; i++) r += n->grid[i];
	return r;
}
double NestedSum(struct Nested n, const struct Nested *r) { return sum(&n) == sum(r) ? sum(r) : -1; }
struct Nested NestedMake(int seed) {
	struct Nested n = {1, {seed, seed / 2.0}, {5, 6, 7, 8, 9}, {2.5f, 4.25f, 5.25f}};
	return n;
}
void FlagsFlip(struct Flags *f) { if (f->on) f->level *= 2; f->on = !f->on; }
double Many(int a, struct Pixel b, struct Point c, struct Point d, struct Point e, struct Point f) {
	return a + b.r + b.g + b.b + c.x + c.y + d.x + d.y + e.x + e.y + f.x + f.y;
}
static struct Session only;
struct Session *SessionOpen(int start) { only.count = start; return &only; }
int SessionCount(const struct Session *s) { return s->count; }
double HandlerRun(struct Handler h, struct Point p) { return h.run(p, h.session); }
struct Node { int value; struct Node *next; };
static struct Node end = {40, 0}, begin = {2, &end};
struct Node *ListHead(void) { return &begin; }
int ListSum(const struct Node *n) { int s = 0; for (; n; n = n->next) s += n->value; return s; }
int sec_entry(void);
int main(void) { return sec_entry(); }
