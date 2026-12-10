#include "main.h"

static void *saved;

// keep stores a Go pointer past the end of the call, so it takes a reference.
void keep(void *p) {
	tinygo_retain(p);
	saved = p;
}

void *kept(void) {
	return saved;
}

void drop(void) {
	tinygo_release(saved);
	saved = 0;
}

// roundtrip owns the reference that makeBox returns.
int roundtrip(void) {
	void *box = makeBox(7);
	int value = boxValue(box);
	tinygo_release(box);
	return value;
}
