// The C side of unions.sec.
union Value { int whole; double real; }; union Vector { double parts[4]; double first; };
union Bytes { unsigned char text[5]; short number; }; struct Message { int kind; union Value value; };
union Value ValueDouble(union Value v) { v.real *= 2; return v; }
union Vector VectorTurn(union Vector v) { union Vector r = {{v.parts[3], v.parts[2], v.parts[1], v.parts[0]}}; return r; }
union Bytes BytesNext(union Bytes b) { for (int i = 0; i < 5; i++) b.text[i]++; return b; }
struct Message MessageNext(struct Message e) { e.kind++; e.value.whole++; return e; }
void MessageSet(struct Message *e, double real) { e->kind++; e->value.real = real; }
int Sizes(unsigned long v, unsigned long w, unsigned long b, unsigned long e) {
  return v != sizeof(union Value) || w != sizeof(union Vector) || b != sizeof(union Bytes) || e != sizeof(struct Message);
}
int sec_entry(void);
int main(void) { return sec_entry(); }
