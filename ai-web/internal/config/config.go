// Package config reads the BFF settings from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Mode selects where the portal BFF gets its data.
type Mode string

const (
	// ModeAPI calls AI-API, the open API Facade, for everything (default).
	// Whether AI-API itself serves saved responses or the real frameworks,
	// and whether it lets writes through, is AI-API's setting.
	ModeAPI Mode = "api"
	// ModeMock runs the BFF alone: saved integration-VM responses and
	// actions simulated in memory, no AI-API needed (demos, tests).
	ModeMock Mode = "mock"
)

type Config struct {
	Addr        string
	Mode        Mode
	FixturesDir string
	// WebDir is the built portal screens (web/dist) to serve next to the API.
	// Empty: API only (development, where Vite serves the screens).
	WebDir    string
	Namespace string

	// AIAPIURL is AI-API's base address (without /v1).
	AIAPIURL string

	// Sign-in (BFF_AUTH_MODE=jwt): AuthIssuer is the Keycloak realm address
	// the browser uses (the "iss" of tokens), AuthDiscoveryURL where the
	// realm's discovery document is read (may be the in-network address),
	// AuthClientID the portal client, and PublicURL the address the browser
	// uses for the portal.
	AuthMode         string
	AuthIssuer       string
	AuthDiscoveryURL string
	AuthClientID     string
	PublicURL        string

	// InfraID is the CB-Tumblebug infra new nodes join as node groups.
	InfraID string
	// ImagesFile is an optional JSON file {specId: imageId} that adds to or
	// replaces the built-in default images.
	ImagesFile string
	// FallbacksFile is an optional JSON file {specId: [specId, ...]} that adds
	// to or replaces the built-in fallback specs (tried when out of stock).
	FallbacksFile string
	// RootDiskGiB is the root disk of a new node.
	RootDiskGiB int

	UpstreamTimeout time.Duration
	// MockSpeed scales the simulated step durations in mock mode.
	MockSpeed float64
	// VLLMMarginGiB and OllamaMarginGiB are the VRAM margins added to an
	// artifact's download size when judging whether it fits a GPU.
	VLLMMarginGiB   float64
	OllamaMarginGiB float64
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envFloat(key string, def float64) (float64, error) {
	v := env(key, "")
	if v == "" {
		return def, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return f, nil
}

// Load reads the configuration and validates it.
func Load() (Config, error) {
	c := Config{
		Addr:          env("BFF_ADDR", ":8080"),
		Mode:          Mode(env("BFF_MODE", string(ModeAPI))),
		WebDir:        env("BFF_WEB_DIR", ""),
		FixturesDir:   env("BFF_FIXTURES_DIR", ""), // empty: use the fixtures built into the binary
		Namespace:     env("NS_ID", "gpu-vm"),
		AIAPIURL:      env("AIAPI_URL", "http://localhost:8081"),
		InfraID:       env("BFF_INFRA_ID", "gpu-vm"),
		ImagesFile:    env("BFF_IMAGES_FILE", ""),
		FallbacksFile: env("BFF_FALLBACKS_FILE", ""),

		AuthMode:         env("BFF_AUTH_MODE", "off"),
		AuthIssuer:       env("BFF_AUTH_ISSUER", ""),
		AuthDiscoveryURL: env("BFF_AUTH_DISCOVERY_URL", ""),
		AuthClientID:     env("BFF_AUTH_CLIENT_ID", "portal"),
		PublicURL:        env("BFF_PUBLIC_URL", ""),
	}
	if c.Mode == "live" { // the name before AI-API was split out
		c.Mode = ModeAPI
	}
	disk, err := envFloat("BFF_ROOT_DISK_GIB", 128)
	if err != nil {
		return c, err
	}
	c.RootDiskGiB = int(disk)
	timeout, err := envFloat("BFF_UPSTREAM_TIMEOUT_SECONDS", 30)
	if err != nil {
		return c, err
	}
	c.UpstreamTimeout = time.Duration(timeout * float64(time.Second))
	if c.MockSpeed, err = envFloat("BFF_MOCK_SPEED", 1); err != nil {
		return c, err
	}
	if c.VLLMMarginGiB, err = envFloat("BFF_VLLM_MARGIN_GIB", 4); err != nil {
		return c, err
	}
	if c.OllamaMarginGiB, err = envFloat("BFF_OLLAMA_MARGIN_GIB", 1.5); err != nil {
		return c, err
	}
	switch c.Mode {
	case ModeAPI, ModeMock:
	default:
		return c, fmt.Errorf("BFF_MODE must be api or mock, got %q", c.Mode)
	}
	switch c.AuthMode {
	case "off":
	case "jwt":
		if c.Mode == ModeMock {
			return c, fmt.Errorf("BFF_AUTH_MODE=jwt needs BFF_MODE=api (the mock mode has no AI-API to check roles)")
		}
		if c.AuthIssuer == "" || c.PublicURL == "" {
			return c, fmt.Errorf("BFF_AUTH_MODE=jwt needs BFF_AUTH_ISSUER and BFF_PUBLIC_URL")
		}
	default:
		return c, fmt.Errorf("BFF_AUTH_MODE must be off or jwt, got %q", c.AuthMode)
	}
	return c, nil
}
