/* The C side of long_double.sec: the same declarations, checked by C. */
#include <float.h>
#include <math.h>

struct One { long double value; };
struct Pair { long double real, imag; };
struct Tagged { int kind; long double value; unsigned char tail; };
union Either { long double value; unsigned long long whole; };
union Same { long double first, second; };

long double Tenth(void) { return 0.1L; }
long double Tiny(void) { return LDBL_TRUE_MIN; }
long double Huge(void) { return 1.0e4932L; }
long double NotANumber(void) { return __builtin_nanl(""); }
long double Halve(long double value) { return value / 2; }
long double Many(int a, long double b, double c, long double d, long e, long double f) {
    return a + b + c + d + e + f - (a == 1 && c == 2 && e == 4 ? 0 : 100);
}
struct One OneNext(struct One value) { value.value += 1; return value; }
struct Pair PairSwap(struct Pair value) { return (struct Pair){value.imag, value.real}; }
struct Tagged TaggedNext(struct Tagged value) { value.kind++; value.value += 1; value.tail++; return value; }
union Either EitherNext(union Either value) { value.value += 1; return value; }
union Same SameNext(union Same value) { value.first += 1; return value; }
void Store(long double *value) { *value = 0.1L; }
void StoreTagged(struct Tagged *value) { value->value = 0.1L; }
long double Remainder(long double left, long double right) { return fmodl(left, right); }
int Sizes(unsigned long one, unsigned long pair, unsigned long tagged) {
    return one == sizeof(struct One) && pair == sizeof(struct Pair) && tagged == sizeof(struct Tagged);
}

extern int sec_entry(void);
int main(void) { return sec_entry(); }
