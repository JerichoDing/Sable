//go:build darwin && cgo

package planning

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework EventKit -framework Foundation -framework CoreGraphics

#include <stdlib.h>

extern char *sable_ek_auth_status(const char *kind);
extern char *sable_ek_request_access(const char *kind, int timeout_ms);
extern char *sable_ek_list_targets(const char *kind, int writable_only);
extern char *sable_ek_list_items(const char *kind, const char *target_id, long long from_ms, long long to_ms);
extern char *sable_ek_upsert_item(const char *json_payload);
extern char *sable_ek_remove_item(const char *kind, const char *external_id);
extern void sable_ek_start_observing(void);
extern void sable_ek_stop_observing(void);
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"unsafe"
)

var (
	ekObsMu   sync.RWMutex
	ekObsNext int
	ekObsMap  = make(map[int]func())
)

//export sableEventKitStoreChanged
func sableEventKitStoreChanged() {
	ekObsMu.RLock()
	fns := make([]func(), 0, len(ekObsMap))
	for _, fn := range ekObsMap {
		fns = append(fns, fn)
	}
	ekObsMu.RUnlock()
	for _, fn := range fns {
		go fn()
	}
}

type darwinEventKitClient struct{}

func NewSystemEventKitClient() EventKitClient { return &darwinEventKitClient{} }

func (*darwinEventKitClient) Supported() bool { return true }

type ekEnvelope[T any] struct {
	Data  T      `json:"data"`
	Error string `json:"error"`
}

func decodeEK[T any](raw *C.char) (T, error) {
	var zero T
	if raw == nil {
		return zero, errors.New("EventKit returned null")
	}
	defer C.free(unsafe.Pointer(raw))
	s := C.GoString(raw)
	var env ekEnvelope[T]
	if err := json.Unmarshal([]byte(s), &env); err != nil {
		return zero, err
	}
	if env.Error != "" {
		return zero, errors.New(env.Error)
	}
	return env.Data, nil
}

func (*darwinEventKitClient) AuthorizationStatus(kind string) EventKitAuthStatus {
	ck := C.CString(kind)
	defer C.free(unsafe.Pointer(ck))
	raw := C.sable_ek_auth_status(ck)
	defer C.free(unsafe.Pointer(raw))
	return EventKitAuthStatus(C.GoString(raw))
}

func (*darwinEventKitClient) RequestAccess(ctx context.Context, kind string) (EventKitAuthStatus, error) {
	if err := ctx.Err(); err != nil {
		return EventKitAuthNotDetermined, err
	}
	ck := C.CString(kind)
	defer C.free(unsafe.Pointer(ck))
	res, err := decodeEK[struct {
		Status string `json:"status"`
	}](C.sable_ek_request_access(ck, 12000))
	if err != nil {
		return EventKitAuthDenied, err
	}
	return EventKitAuthStatus(res.Status), nil
}

func (*darwinEventKitClient) ListTargets(ctx context.Context, kind string, writableOnly bool) ([]EventKitTarget, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ck := C.CString(kind)
	defer C.free(unsafe.Pointer(ck))
	wo := C.int(0)
	if writableOnly {
		wo = 1
	}
	return decodeEK[[]EventKitTarget](C.sable_ek_list_targets(ck, wo))
}

func (*darwinEventKitClient) ListItems(ctx context.Context, kind, targetID string, fromMS, toMS int64) ([]EventKitItem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ck := C.CString(kind)
	defer C.free(unsafe.Pointer(ck))
	ct := C.CString(targetID)
	defer C.free(unsafe.Pointer(ct))
	return decodeEK[[]EventKitItem](C.sable_ek_list_items(ck, ct, C.longlong(fromMS), C.longlong(toMS)))
}

func (*darwinEventKitClient) UpsertItem(ctx context.Context, item EventKitItem) (EventKitItem, error) {
	if err := ctx.Err(); err != nil {
		return EventKitItem{}, err
	}
	b, err := json.Marshal(item)
	if err != nil {
		return EventKitItem{}, err
	}
	cp := C.CString(string(b))
	defer C.free(unsafe.Pointer(cp))
	return decodeEK[EventKitItem](C.sable_ek_upsert_item(cp))
}

func (*darwinEventKitClient) RemoveItem(ctx context.Context, kind, _ string, externalID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ck := C.CString(kind)
	defer C.free(unsafe.Pointer(ck))
	ce := C.CString(externalID)
	defer C.free(unsafe.Pointer(ce))
	_, err := decodeEK[map[string]any](C.sable_ek_remove_item(ck, ce))
	return err
}

func (*darwinEventKitClient) SubscribeChanges(onChange func()) func() {
	if onChange == nil {
		return func() {}
	}
	ekObsMu.Lock()
	id := ekObsNext
	ekObsNext++
	ekObsMap[id] = onChange
	first := len(ekObsMap) == 1
	ekObsMu.Unlock()
	if first {
		C.sable_ek_start_observing()
	}
	return func() {
		ekObsMu.Lock()
		delete(ekObsMap, id)
		empty := len(ekObsMap) == 0
		ekObsMu.Unlock()
		if empty {
			C.sable_ek_stop_observing()
		}
	}
}
