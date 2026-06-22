package openrouter

import (
	"github.com/lowerkey/cmc/internal/provider/openai"
)

func New(apiKey string) *openai.Client {
	return openai.NewWithBase(apiKey, "https://openrouter.ai/api/v1")
}
