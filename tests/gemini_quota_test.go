package tests

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/denis1011101/super_cm_bot/app"
)

const geminiDailyQuotaResponse = `{"error":{"code":429,"message":"Quota exhausted","details":[` +
	`{"@type":"type.googleapis.com/google.rpc.QuotaFailure","violations":[` +
	`{"quotaId":"GenerateRequestsPerDayPerProjectPerModel-FreeTier"}]},` +
	`{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"1209s"}]}}`

func geminiQuotaTestResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

const geminiQuotaSuccessResponse = `{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`

func TestNewGeminiAgentAPIKeysEnv(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys string
		want []string
	}{
		{name: "ordered list takes precedence", keys: " first, , first, second ", want: []string{"first", "second"}},
		{name: "empty list uses single key", keys: " , ", want: []string{"legacy"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GEMINI_API_KEYS", tc.keys)
			t.Setenv("GEMINI_API_KEY", "legacy")
			t.Setenv("GEMINI_FALLBACK_MODEL", "")
			var got []string
			originalTransport := http.DefaultTransport
			http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				key := r.Header.Get("x-goog-api-key")
				got = append(got, key)
				if key == "first" {
					return geminiQuotaTestResponse(http.StatusTooManyRequests, geminiDailyQuotaResponse), nil
				}
				return geminiQuotaTestResponse(http.StatusOK, geminiQuotaSuccessResponse), nil
			})
			t.Cleanup(func() { http.DefaultTransport = originalTransport })

			agent := app.NewGeminiAgent(nil, nil, "")
			reply, err := geminiAgentCallLLM(agent, context.Background(), "system", "user", "user", false)
			if err != nil || reply != "ok" || !slices.Equal(got, tc.want) {
				t.Fatalf("reply = %q, err = %v, keys = %v, want %v", reply, err, got, tc.want)
			}
		})
	}
}

func TestGeminiAgentDailyQuotaSearchFallsBack(t *testing.T) {
	const searchModel = "gemini-2.5-flash-lite"
	const fallbackModel = "gemini-3.8-flash"
	var got []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		model := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1beta/models/"), ":generateContent")
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		got = append(got, model+"/"+r.Header.Get("x-goog-api-key"))
		if model == searchModel {
			if !strings.Contains(string(body), "google_search") {
				t.Error("search model retried without tools despite exhausted quota")
			}
			return geminiQuotaTestResponse(http.StatusTooManyRequests, geminiDailyQuotaResponse), nil
		}
		if strings.Contains(string(body), "google_search") {
			t.Error("fallback model received search tools")
		}
		return geminiQuotaTestResponse(http.StatusOK, geminiQuotaSuccessResponse), nil
	})}
	agent := app.NewGeminiAgentWithConfig(app.GeminiAgentConfig{
		Client:         client,
		APIKeys:        []string{"first", "second"},
		Model:          searchModel,
		SearchModel:    searchModel,
		FallbackModels: []string{fallbackModel},
	})
	reply, err := geminiAgentCallLLM(agent, context.Background(), "system", "user", "поищи", true)
	want := []string{searchModel + "/first", searchModel + "/second", fallbackModel + "/first"}
	if err != nil || reply != "ok" || !slices.Equal(got, want) {
		t.Fatalf("reply = %q, err = %v, routes = %v, want %v", reply, err, got, want)
	}
}

func TestGeminiAgentTemporaryRateLimit(t *testing.T) {
	for _, tc := range []struct {
		name       string
		retryDelay string
		wantKeys   []string
		wantWait   time.Duration
	}{
		{name: "retries once then switches keys", retryDelay: "3.25s", wantKeys: []string{"first", "first", "second"}, wantWait: 3250 * time.Millisecond},
		{name: "delay over budget switches immediately", retryDelay: "300s", wantKeys: []string{"first", "second"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var got []string
				client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					key := r.Header.Get("x-goog-api-key")
					got = append(got, key)
					if key == "first" {
						body := `{"error":{"code":429,"details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"` + tc.retryDelay + `"}]}}`
						return geminiQuotaTestResponse(http.StatusTooManyRequests, body), nil
					}
					return geminiQuotaTestResponse(http.StatusOK, geminiQuotaSuccessResponse), nil
				})}
				agent := app.NewGeminiAgentWithConfig(app.GeminiAgentConfig{
					Client:         client,
					APIKeys:        []string{"first", "second"},
					FallbackModels: []string{},
				})
				start := time.Now()
				reply, err := geminiAgentCallLLM(agent, context.Background(), "system", "user", "user", false)
				if err != nil || reply != "ok" || !slices.Equal(got, tc.wantKeys) || time.Since(start) != tc.wantWait {
					t.Fatalf("reply = %q, err = %v, keys = %v, elapsed = %s", reply, err, got, time.Since(start))
				}
			})
		})
	}
}
