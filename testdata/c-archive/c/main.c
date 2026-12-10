#include <stdio.h>

void hello(void);
void *makeBox(int value);
int boxValue(void *box);
void tinygo_release(void *p);

int main(void) {
	setvbuf(stdout, NULL, _IONBF, 0);
	hello();
	void *box = makeBox(42);
	printf("C holds %d\n", boxValue(box));
	tinygo_release(box);
	printf("C released it\n");
	return 0;
}
