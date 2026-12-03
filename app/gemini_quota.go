package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type geminiKeyRoute struct {
	model    string
	keyIndex int
}

// Rotation belongs to one response, including its search and plain requests.
type geminiKeyRotation struct {
	preferred int
	exhausted map[geminiKeyRoute]error
}

func normalizeGeminiAPIKeys(keys []string, singleKey string) []string {
	var normalized []string
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		normalized = append(normalized, key)
	}
	singleKey = strings.TrimSpace(singleKey)
	if len(normalized) == 0 && singleKey != "" {
		return []string{singleKey}
	}
	return normalized
}

func (a *GeminiAgent) generateContentForModel(ctx context.Context, model string, reqData GeminiRequest, keys *geminiKeyRotation, retryNonQuotaErrors bool) (string, error) {
	var lastErr error
	for offset := range len(a.apiKeys) {
		keyIndex := (keys.preferred + offset) % len(a.apiKeys)
		route := geminiKeyRoute{model: model, keyIndex: keyIndex}
		if err := keys.exhausted[route]; err != nil {
			lastErr = err
			continue
		}

		for attempt := range a.maxAttempts {
			reply, err := a.executeGenerateContentWithModel(ctx, model, a.apiKeys[keyIndex], reqData)
			if err == nil {
				return reply, nil
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return "", ctxErr
			}
			lastErr = err

			var delay time.Duration
			if rateErr := geminiRateLimitError(err); rateErr != nil {
				daily, retryAfter := rateErr.quota()
				if daily {
					keys.exhausted[route] = err
					log.Printf("GeminiAgent.callLLM: daily quota exhausted for %s (key %d/%d)", model, keyIndex+1, len(a.apiKeys))
					break
				}
				if attempt > 0 || a.maxAttempts == 1 {
					log.Printf("GeminiAgent.callLLM: rate limited on %s (key %d/%d), skipping key for this model", model, keyIndex+1, len(a.apiKeys))
					break
				}
				delay = retryAfter
				if delay == 0 {
					delay = a.retryDelay(attempt)
				}
				if deadline, ok := ctx.Deadline(); ok && delay >= time.Until(deadline) {
					log.Printf("GeminiAgent.callLLM: rate limited on %s (key %d/%d), retry delay %s exceeds remaining time", model, keyIndex+1, len(a.apiKeys), delay)
					break
				}
				log.Printf("GeminiAgent.callLLM: rate limited on %s (key %d/%d), retrying after %s", model, keyIndex+1, len(a.apiKeys), delay)
			} else {
				if !retryNonQuotaErrors || !isRetryableGeminiError(err) {
					keys.preferred = keyIndex
					return "", err
				}
				log.Printf("GeminiAgent.callLLM: %s attempt %d/%d failed: %v", model, attempt+1, a.maxAttempts, err)
				if attempt+1 == a.maxAttempts {
					keys.preferred = keyIndex
					return "", err
				}
				delay = a.retryDelay(attempt)
			}

			if err := sleepWithContext(ctx, delay); err != nil {
				return "", err
			}
		}
	}
	return "", lastErr
}

func geminiRateLimitError(err error) *geminiAPIError {
	var apiErr *geminiAPIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusTooManyRequests {
		return apiErr
	}
	return nil
}

var geminiDailyQuotaText = regexp.MustCompile(`(?i)\b(?:per\s+day|daily)\b`)
var geminiRetryAfterText = regexp.MustCompile(`(?i)\bretry\s+(?:in|after)\s+(\d+(?:\.\d+)?)\s*(?:s|sec|secs|second|seconds)\b`)

// quota uses the structured quota IDs first because daily and minute limits
// can report the same metric. Some responses only include a message.
func (e *geminiAPIError) quota() (daily bool, retryAfter time.Duration) {
	var response struct {
		Error struct {
			Message string `json:"message"`
			Details []struct {
				Type       string `json:"@type"`
				RetryDelay string `json:"retryDelay"`
				Violations []struct {
					QuotaID string `json:"quotaId"`
				} `json:"violations"`
			} `json:"details"`
		} `json:"error"`
	}
	message := e.Body
	hasQuotaID := false
	if json.Unmarshal([]byte(e.Body), &response) == nil {
		message = response.Error.Message
		for _, detail := range response.Error.Details {
			switch detail.Type {
			case "type.googleapis.com/google.rpc.QuotaFailure":
				for _, violation := range detail.Violations {
					if strings.Contains(strings.ToLower(violation.QuotaID), "perday") {
						return true, 0
					}
					hasQuotaID = hasQuotaID || violation.QuotaID != ""
				}
			case "type.googleapis.com/google.rpc.RetryInfo":
				if delay, err := time.ParseDuration(detail.RetryDelay); err == nil {
					retryAfter = max(retryAfter, delay)
				}
			}
		}
	}
	if !hasQuotaID && geminiDailyQuotaText.MatchString(message) {
		return true, 0
	}
	if retryAfter == 0 {
		if match := geminiRetryAfterText.FindStringSubmatch(message); len(match) > 0 {
			retryAfter, _ = time.ParseDuration(match[1] + "s")
		}
	}
	return false, retryAfter
}
