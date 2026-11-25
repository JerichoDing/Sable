package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/services/settings"
)

type reconnectModelClient struct {
	piClientRef
	result       protocol.ListModelsResponse
	err          error
	beforeReturn func()
}

func (c *reconnectModelClient) ListModels(context.Context) (protocol.ListModelsResponse, error) {
	if c.beforeReturn != nil {
		c.beforeReturn()
	}
	return c.result, c.err
}

func TestModelReloadIgnoresPreviousConnectionResultAndError(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(map[bool]string{false: "result", true: "error"}[failure], func(t *testing.T) {
			a := modelTestApp(t)
			a.modelLoadEpoch = 1
			a.channelLoading = true
			current := []protocol.ModelInfo{{ID: "alpha/one", Name: "Current", Provider: "alpha"}}
			a.syncChatModels(current)
			old := &reconnectModelClient{result: protocol.ListModelsResponse{Models: []protocol.ModelInfo{{ID: "old/model"}}}}
			if failure {
				old.err = errors.New("old connection failed")
			}
			old.beforeReturn = func() { a.modelLoadEpoch++ }
			a.loadModels(old, 1)
			if !a.channelLoading || a.channelModelsError != "" || len(a.channelModels) != 1 || a.channelModels[0].ID != "alpha/one" {
				t.Fatal("old connection replaced catalog or cleared the new loading state")
			}
			a.loadModels(&reconnectModelClient{result: protocol.ListModelsResponse{Models: current}}, 2)
			if a.channelLoading || a.channelModelsError != "" {
				t.Fatal("current connection did not finish loading")
			}
		})
	}
}

func TestModelReloadDoesNotOverwriteUnreadableSettings(t *testing.T) {
	a := modelTestApp(t)
	path := filepath.Join(t.TempDir(), "settings.json")
	original := []byte("{ broken settings retained")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	a.settingsStore = settings.NewStore(path)
	a.modelLoadEpoch = 1
	a.loadModels(&reconnectModelClient{}, 1)
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(original) {
		t.Fatal("catalog reload overwrote unreadable settings")
	}
	if a.model != "alpha/one" {
		t.Fatal("failed persistence changed default model")
	}
}
