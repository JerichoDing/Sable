package memory

import (
	"errors"
	"fmt"
	"testing"

	"mygo-pilot/internal/pi"
)

func TestClassify(t *testing.T) {
	conflict := &pi.RPCError{Method: "writeMemory", Code: -32001, Message: "内容冲突"}
	if err := Classify(conflict); !IsRevConflict(err) {
		t.Fatalf("want ErrRevConflict, got %v", err)
	}
	notFound := &pi.RPCError{Method: "readMemory", Code: -32002, Message: "不存在"}
	if err := Classify(notFound); !IsNotFound(err) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	other := &pi.RPCError{Method: "writeMemory", Code: -32603, Message: "boom"}
	if err := Classify(other); !errors.Is(err, ErrRevConflict) || !errors.Is(err, ErrNotFound) {
		// 其他码原样返回（非哨兵）。
		if _, ok := err.(*pi.RPCError); !ok {
			t.Fatalf("other codes should pass through, got %T", err)
		}
	}
	plain := fmt.Errorf("plain")
	if Classify(plain) != plain {
		t.Fatal("non-RPC error must pass through unchanged")
	}
}
