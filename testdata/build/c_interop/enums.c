// The C side of enums.sec.
enum Color { Red = 1, Green, Blue }; enum Level { Low=-5, Mid, High=7 }; enum Wide { Small=1, Big=5000000000 };
struct Pen { enum Color color; enum Level level; enum Wide wide; };
enum Color NextColor(enum Color c) { return c + 1; }
void Raise(enum Level *l) { (*l)++; }
struct Pen PenMake(enum Color c, enum Wide w) { struct Pen p = {c, High, w}; return p; }
long PenSum(struct Pen p) { return p.color + p.level + (long)p.wide; }
int sec_entry(void);
int main(void) { return sec_entry(); }
