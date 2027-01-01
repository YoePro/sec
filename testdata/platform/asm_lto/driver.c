/* A separately compiled LTO caller observes the Sec module twice. */
extern int sec_test_entry(void);
int main(void) {
    if (sec_test_entry() != 42) return 80;
    if (sec_test_entry() != 42) return 81;
    return 42;
}
