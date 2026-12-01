package retrieval

import (
	"os"
	"strings"
)

const (
	sharedLLMModel   = "deepseek-v4.1-flash-1017"
	sharedLLMBaseURL = "https://lumos.diandian.info/winky/deepseek/v1"
	sharedLLMKeyEnv  = "WINKY_API_KEY"
)

// SharedLLMSettings returns the OpenAI-compatible endpoint configuration that
// Nexus LLM features share, so other features reuse the same environment
// variables instead of storing keys. The API key itself is read from the named
// environment variable by the caller.
func SharedLLMSettings() (model, baseURL, apiKeyEnv string) {
	return sharedEnv("NEXUS_KB_QUERY_REWRITE_MODEL", sharedLLMModel),
		sharedEnv("NEXUS_KB_QUERY_REWRITE_BASE_URL", sharedLLMBaseURL),
		sharedEnv("NEXUS_KB_QUERY_REWRITE_API_KEY_ENV", sharedLLMKeyEnv)
}

func sharedEnv(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
