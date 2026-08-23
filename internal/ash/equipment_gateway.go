package ash

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/vance1852/gofire/internal/repository"
)

const defaultEquipmentResponseLimit int64 = 64 << 10

// HTTPStabilizer starts a physical ash-stabilization cycle through the plant
// equipment gateway. The attempt number is part of the idempotency key so an
// ambiguous HTTP retry cannot start the same cycle twice.
type HTTPStabilizer struct {
	Client           *http.Client
	BaseURL          string
	Token            string
	MaxResponseBytes int64
}

func (g HTTPStabilizer) Stabilize(ctx context.Context, lotID int64, attempt int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if g.Client == nil || strings.TrimSpace(g.Token) == "" || lotID <= 0 || attempt <= 0 {
		return repository.Permanent(fmt.Errorf("stabilization equipment gateway configuration is invalid"))
	}
	endpoint, err := equipmentEndpoint(g.BaseURL)
	if err != nil {
		return repository.Permanent(err)
	}
	payload, err := json.Marshal(map[string]any{"lot_id": lotID, "attempt": attempt})
	if err != nil {
		return repository.Permanent(fmt.Errorf("encode stabilization request: %w", err))
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return repository.Permanent(fmt.Errorf("create stabilization request: %w", err))
	}
	request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(g.Token))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Idempotency-Key", fmt.Sprintf("ash-stabilization:%d:%d", lotID, attempt))

	response, err := g.Client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("call stabilization equipment gateway: %w", err)
	}
	defer response.Body.Close()
	limit := g.MaxResponseBytes
	if limit <= 0 {
		limit = defaultEquipmentResponseLimit
	}
	_, readErr := io.Copy(io.Discard, io.LimitReader(response.Body, limit+1))
	if readErr != nil {
		return fmt.Errorf("read stabilization equipment response: %w", readErr)
	}
	if response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices {
		return nil
	}
	statusErr := fmt.Errorf("stabilization equipment gateway returned HTTP %d", response.StatusCode)
	if response.StatusCode >= http.StatusBadRequest && response.StatusCode < http.StatusInternalServerError &&
		response.StatusCode != http.StatusRequestTimeout && response.StatusCode != http.StatusTooEarly && response.StatusCode != http.StatusTooManyRequests {
		return repository.Permanent(statusErr)
	}
	return statusErr
}

func equipmentEndpoint(rawBaseURL string) (string, error) {
	base, err := url.Parse(strings.TrimSpace(rawBaseURL))
	if err != nil || base.Scheme == "" || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return "", fmt.Errorf("stabilization equipment gateway URL is invalid")
	}
	base.RawQuery = ""
	base.Fragment = ""
	base.Path = path.Join(base.Path, "v1", "stabilization", "runs")
	return base.String(), nil
}
