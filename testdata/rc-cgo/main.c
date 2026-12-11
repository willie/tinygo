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

// borrow owns the references that boxSame and heldBox return.
int borrow(void) {
	void *box = makeBox(9);
	void *same = boxSame(box);
	tinygo_release(box);
	int value = boxValue(same);
	tinygo_release(same);
	void *held = heldBox();
	value += boxValue(held);
	tinygo_release(held);
	return value;
}
