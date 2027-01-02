#ifndef COMPOZY_INPUT_DETECTOR_H
#define COMPOZY_INPUT_DETECTOR_H

#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>

// The only data that can leave an OS callback are the device class and origin.
static void report_input(bool keyboard, bool synthetic) {
  if (printf("%s %s\n", keyboard ? "keyboard" : "mouse",
             synthetic ? "synthetic" : "physical") < 0)
    exit(1);
}

// The platform must return an error if it loses the input stream.
int watch_input(void);

#endif
