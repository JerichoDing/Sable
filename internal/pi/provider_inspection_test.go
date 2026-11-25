package pi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

// Exercise the compiled sidecar RPC end to end against a local fixture only.
func TestInspectProviderDraftRPC(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer rpc-fixture-key" {
			t.Errorf("unexpected provider request path=%s", r.URL.Path)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"fixture-model"}]}`)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	req := protocol.InspectProviderRequest{Operation: "fetch", ProviderID: "inspection-rpc-fixture", BaseURL: server.URL + "/v1", API: "openai-responses", APIKey: "rpc-fixture-key"}
	res, err := c.InspectProvider(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Models) != 1 || res.Models[0].ID != "fixture-model" {
		t.Fatalf("wrong catalog: %+v", res)
	}
	req.Operation = "test"
	res, err = c.InspectProvider(ctx, req)
	if err != nil || res.Message == "" || len(res.Models) != 0 {
		t.Fatalf("test result=%+v err=%v", res, err)
	}
}
