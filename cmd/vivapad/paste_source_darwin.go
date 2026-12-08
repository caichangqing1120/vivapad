//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <dispatch/dispatch.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

static int vivapad_clipboard_source(int rtf, size_t limit, uint8_t **out_data, size_t *out_len) {
    __block int status = 1;
    void (^operation)(void) = ^{
        @autoreleasepool {
            NSPasteboardType type = rtf ? NSPasteboardTypeRTF : NSPasteboardTypeHTML;
            NSPasteboard *board = [NSPasteboard generalPasteboard];
            if (board == nil || ![board availableTypeFromArray:@[type]]) {
                return;
            }
            NSData *source = [board dataForType:type];
            if (source == nil || [source length] == 0) {
                return;
            }
            NSUInteger length = [source length];
            if (length > (NSUInteger)limit) {
                status = 2;
                return;
            }
            uint8_t *copy = (uint8_t *)malloc(length);
            if (copy == NULL) {
                status = 3;
                return;
            }
            memcpy(copy, [source bytes], length);
            *out_data = copy;
            *out_len = (size_t)length;
            status = 0;
        }
    };
    if ([NSThread isMainThread]) {
        operation();
    } else {
        dispatch_sync(dispatch_get_main_queue(), operation);
    }
    return status;
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

func nativeClipboardSource(format clipboardSourceFormat, limit int) ([]byte, error) {
	var data *C.uint8_t
	var length C.size_t
	rtf := C.int(0)
	if format == clipboardRTFSource {
		rtf = 1
	}
	switch C.vivapad_clipboard_source(rtf, C.size_t(limit), &data, &length) {
	case 0:
		defer C.free(unsafe.Pointer(data))
		return C.GoBytes(unsafe.Pointer(data), C.int(length)), nil
	case 1:
		return nil, errNoClipboardSource
	case 2:
		return nil, errClipboardSourceTooLarge
	default:
		return nil, errors.New("read clipboard source: out of memory")
	}
}
