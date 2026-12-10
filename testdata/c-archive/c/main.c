#include <stdio.h>

#include "libgo.h"

int main(void) {
	setvbuf(stdout, NULL, _IONBF, 0);
	hello();
	void *box = makeBox(42);
	printf("C holds %d\n", boxValue(box));
	tinygo_release(box);
	printf("C released it\n");
	printf("narrow %d\n", narrow(0x1ff));
	printf("widen %d\n", widen8(0x1ff));
	printf("first %d\n", first(40, 2));
	return 0;
}
