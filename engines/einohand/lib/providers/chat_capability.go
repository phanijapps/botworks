package providers

import (
	"encoding/json"
	"slices"
	"strings"

	"zbot/engine/einohand/lib/modelsdev"
)

// Chat capability is a presentation fact, independent of routing authority.
const (
	ChatModel        = "chat"
	NonChatModel     = "non_chat"
	UnknownChatModel = "unknown"
)

// Provider list metadata is optional and may have unrelated shapes.
func discoveredChatCapability(taskRaw, typeRaw, architectureRaw json.RawMessage) string {
	var task string
	if json.Unmarshal(taskRaw, &task) != nil || task == "" {
		if json.Unmarshal(typeRaw, &task) != nil {
			task = ""
		}
	}
	var architecture struct {
		Input  []string `json:"input_modalities"`
		Output []string `json:"output_modalities"`
	}
	if json.Unmarshal(architectureRaw, &architecture) != nil {
		return declaredChatCapability(task, nil, nil)
	}
	return declaredChatCapability(task, architecture.Input, architecture.Output)
}

func declaredChatCapability(task string, input, output []string) string {
	switch strings.ToLower(task) {
	case "embedding", "embeddings", "rerank", "reranking", "classification", "moderation", "image-generation", "text-to-image", "text-to-speech", "speech-to-text", "transcription", "decision", "classifier", "routing", "router", "safety", "image_generation", "text_to_speech", "speech_to_text", "video-generation":
		return NonChatModel
	case "chat", "chat-completion", "text-generation", "conversational":
		return ChatModel
	}
	if len(output) == 0 {
		return ""
	}
	if slices.Contains(output, "text") && (len(input) == 0 || slices.Contains(input, "text")) {
		return ChatModel
	}
	return NonChatModel
}

// Known specialist families published by the bound snapshot, including
// models that return text solely for classification or generate images.
func snapshotChatCapability(model *modelsdev.Model) string {
	switch model.Family {
	case "text-embedding", "text-embedding-3", "text-embedding-ada", "nomic-embed-text", "bge-m3", "bge", "mxbai-embed-large", "snowflake-arctic-embed",
		"bge-reranker", "codestral-embed", "cohere-embed", "cohere-embed-fast", "cohere-embed-pro", "cohere-rerank", "cohere-rerank-fast", "cohere-rerank-pro",
		"gemini-embedding", "google-text-embedding", "mistral-embed", "nemotron-embed", "pplx-embed", "qwen-embedding", "qwen-reranker", "titan-embed", "voyage-rerank", "voyage-rerank-lite",
		"llama-guard", "llama-prompt-guard", "gpt-oss-safeguard", "nemotron-safety", "auto", "model-router",
		"gpt-image", "gpt-image-mini", "nano-banana", "nano-banana-lite", "nano-banana-pro", "imagen", "stable-diffusion",
		"flux", "flux-dev", "flux-flex", "flux-klein", "flux-kontext-dev", "flux-kontext-max", "flux-kontext-pro", "flux-max", "flux-pro", "flux-schnell", "flux-video",
		"grok-imagine-image", "grok-imagine-video", "grok-imagine-video-lite", "heygen-video", "mai-image", "mai-image-flash", "muse-image", "qwen-image", "qwen-image-pro", "sora", "veo", "veo-lite",
		"gemini-transcribe", "gemini-tts-flash", "gemini-tts-flash-lite", "gemini-tts-pro", "gpt-transcribe", "gpt-transcribe-mini", "gpt-tts", "grok-transcribe", "grok-tts",
		"mai-transcribe", "qwen-asr-flash", "qwen-tts", "step-asr", "step-tts", "voxtral-transcribe", "voxtral-tts", "whisper":
		return NonChatModel
	}
	if knownSpecialist(model.ID) {
		return NonChatModel
	}
	if model.Modalities != nil {
		if kind := declaredChatCapability("", model.Modalities.Input, model.Modalities.Output); kind != "" {
			return kind
		}
	}
	// Older snapshots retained input modalities and tool/reasoning facts
	// only. A positive tool or reasoning declaration is evidence of a
	// generation model; absence of either leaves it unverified.
	if (model.ToolCall != nil && *model.ToolCall || model.Reasoning != nil && *model.Reasoning) && model.Limit.Output > 0 {
		return ChatModel
	}
	return ""
}

// Known legacy model IDs cover existing cached Ollama embedding entries
// before their next metadata discovery, the explicitly excluded local
// decision model, and routing-only catalog entries.
func knownSpecialist(id string) bool {
	switch strings.ToLower(id) {
	case "nemotron-3.5-decision", "nemotron-3.5-decision:latest", "snowflake-arctic-embed", "snowflake-arctic-embed:latest", "mxbai-embed-large", "mxbai-embed-large:latest", "nomic-embed-text", "nomic-embed-text:latest", "bge-large", "bge-large:latest", "openrouter/auto", "openrouter/auto-code", "openrouter/auto-beta", "openrouter/free", "openrouter/pareto-code", "openrouter/fusion", "typesafe/jev-router":
		return true
	}
	return false
}

// ChatEligibility reports whether this entry belongs in the chat picker.
// Provider facts are usable only for the endpoint that reported them.
func (m CatalogModel) ChatEligibility(provider Provider) string {
	if m.CatalogChatCapability == NonChatModel || knownSpecialist(m.ID) {
		return NonChatModel
	}
	if m.ChatCapabilityFingerprint != "" && m.ChatCapabilityFingerprint == Fingerprint(provider) {
		if m.ChatCapability == ChatModel || m.ChatCapability == NonChatModel {
			return m.ChatCapability
		}
	}
	if m.CatalogChatCapability == ChatModel {
		return ChatModel
	}
	return UnknownChatModel
}
