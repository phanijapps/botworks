package einohand

import (
	"context"
	"errors"
	"testing"

	"github.com/cloudwego/eino/components/model"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
)

func TestChatGPTFenceBeforeEinoModelFactory(t *testing.T) {
	e := New(Deps{NewModel: func(context.Context, providers.Provider, string, string) (model.ToolCallingChatModel, error) {
		t.Error("reserved ChatGPT provider entered the Eino model factory")
		return nil, nil
	}})
	p := providers.Provider{Name: "provisional", Type: config.ProviderTypeChatGPTPlan}
	if _, err := e.newModel(t.Context(), p, "unused", "unused", false); !errors.Is(err, providers.ErrChatGPTProviderNotReady) {
		t.Fatalf("model construction error: %v", err)
	}
}
