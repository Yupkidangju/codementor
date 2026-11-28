package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"codementor/internal/llm"
	"codementor/internal/secret"
	"codementor/internal/session"
)

const maxCatalogPages = 20

// Discover dynamically fetches and normalizes available models from the selected provider API.
// No model IDs or token limits are hardcoded here (ADR-004).
func Discover(ctx context.Context, provider session.ProviderID, baseURL string, vault *secret.Vault, client *http.Client) ([]session.ModelSpec, error) {
	if !session.IsValidProvider(provider) {
		return nil, fmt.Errorf("unsupported provider %q", provider)
	}
	normURL, isLocal, err := llm.ValidateEndpointURL(provider, baseURL)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = llm.NewSecureHTTPClient(0)
	}

	var specs []session.ModelSpec
	err = withOptionalKey(provider, isLocal, vault, func(key []byte) error {
		var fetchErr error
		switch provider {
		case session.ProviderGemini:
			specs, fetchErr = fetchGeminiModels(ctx, client, normURL, key)
		case session.ProviderAnthropic:
			specs, fetchErr = fetchAnthropicModels(ctx, client, normURL, key)
		case session.ProviderOpenAICompat:
			specs, fetchErr = fetchOpenAIModels(ctx, client, normURL, key)
		}
		return fetchErr
	})
	if err != nil {
		return nil, fmt.Errorf("%s model discovery failed: %s", provider, secret.Sanitize(err.Error()))
	}
	return specs, nil
}

func withOptionalKey(provider session.ProviderID, isLocal bool, vault *secret.Vault, fn func(key []byte) error) error {
	if vault == nil {
		if isLocal && provider == session.ProviderOpenAICompat {
			return fn(nil)
		}
		return secret.ErrKeyNotFound
	}
	err := vault.WithDecryptedKey(provider, fn)
	if errors.Is(err, secret.ErrKeyNotFound) && isLocal && provider == session.ProviderOpenAICompat {
		return fn(nil)
	}
	return err
}
