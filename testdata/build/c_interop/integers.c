#include <stdint.h>

typedef __int128 wide;
typedef unsigned __int128 uwide;

struct Wide {
    int tag;
    wide total;
    uintptr_t count;
};

intptr_t NextInt(intptr_t value) { return value + 1; }
uintptr_t NextUint(uintptr_t value) { return value + 1; }
wide NextWide(wide value) { return value + 1; }
uwide NextUnsignedWide(int first, uwide value, int last) { return value + first + last; }
void AddWide(wide *total, wide value) { *total += value; }

struct Wide NextRecord(struct Wide value) {
    value.tag++;
    value.total++;
    value.count++;
    return value;
}

wide Late(intptr_t a, intptr_t b, intptr_t c, intptr_t d, intptr_t e, wide w, intptr_t last) {
    return a + b + c + d + e + w + last;
}

int64_t sec_entry(void);
int main(void) { return (int)sec_entry(); }
