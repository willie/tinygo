// Provided by the TinyGo runtime with -gc=rc.
void tinygo_retain(void *p);
void tinygo_release(void *p);

void keep(void *p);
void *kept(void);
void drop(void);
int roundtrip(void);
int borrow(void);

// Exported by main.go.
void *makeBox(int value);
int boxValue(void *p);
void *boxSame(void *p);
void *heldBox(void);
