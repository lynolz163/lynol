package config

import "os"

// ImportLegacyEnv keeps existing deployments usable. Explicit new values win,
// including an empty value intended to disable a setting.
func ImportLegacyEnv() {
	for _, suffix := range []string{
		"CONFIG", "SKILL_DIR", "PG_DSN", "UPDATE_GITHUB_TOKEN",
		"LLM_PROVIDER", "LLM_MODEL", "LLM_BASE_URL", "LLM_PROXY", "LLM_STREAM",
		"BTW_MAX_OUTPUT_TOKENS", "NOTIFY_ALLOW_LOCAL", "WORKER_CHAT",
	} {
		key := "LYNOL_" + suffix
		if _, set := os.LookupEnv(key); !set {
			if value, ok := os.LookupEnv("ARTEX_" + suffix); ok {
				os.Setenv(key, value)
			}
		}
	}
}
