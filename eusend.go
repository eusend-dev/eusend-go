// Package eusend is the official Go SDK for the Eusend API — the EU-native
// transactional email platform. Its shape mirrors github.com/resend/resend-go,
// so migrating from Resend is largely a `resend` → `eusend` rename.
//
//	client := eusend.NewClient("eu_live_...")
//	sent, err := client.Emails.Send(&eusend.SendEmailRequest{
//	    From:    "Acme <you@yourdomain.com>",
//	    To:      []string{"user@example.com"},
//	    Subject: "Hello",
//	    Html:    "<p>Hello world</p>",
//	})
package eusend

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"math"
	mrand "math/rand"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	version     = "0.21.2"
	userAgent   = "eusend-go/" + version
	contentType = "application/json"
)

var defaultBaseURL = getEnv("EUSEND_BASE_URL", "https://api.eusend.dev/")

var defaultHTTPClient = &http.Client{Timeout: time.Minute}

const (
	// DefaultMaxRetries is Client.MaxRetries for a new client.
	DefaultMaxRetries = 2
	// A Retry-After past this is a quota, not a blip: return the 429 instead of blocking.
	maxRetryAfter = time.Minute
	maxBackoff    = 8 * time.Second
)

// Options is implemented by per-call option structs (e.g. SendEmailOptions).
type Options interface {
	GetIdempotencyKey() string
}

// Client is the entry point to the Eusend API. Create one with NewClient and
// share it across goroutines — it is safe for concurrent use.
type Client struct {
	client    *http.Client
	ApiKey    string
	BaseURL   *url.URL
	UserAgent string
	headers   map[string]string

	// MaxRetries is how many times a failed request is retried (default 2; 0 turns
	// retries off). A RATE_LIMITED 429 is always retried, after the Retry-After the API
	// sends. A network failure or a 5xx is retried only when repeating the request cannot
	// do anything twice: a GET, or a request carrying an Idempotency-Key. Emails.Send and
	// Batch.Send add a key when you pass none, so sends are retried too.
	MaxRetries int

	Emails            EmailsSvc
	Batch             BatchSvc
	ApiKeys           ApiKeysSvc
	Domains           DomainsSvc
	Audiences         AudiencesSvc
	ContactProperties ContactPropertiesSvc
	Topics            TopicsSvc
	Templates         TemplatesSvc
	Webhooks          WebhooksSvc
	Broadcasts        BroadcastsSvc
	Suppressions      SuppressionsSvc
	Reputation        ReputationSvc
	Inbound           InboundSvc
}

// NewClient creates a Client with the given API key. If apiKey is empty, the
// EUSEND_API_KEY environment variable is used.
func NewClient(apiKey string) *Client {
	if apiKey == "" {
		apiKey = os.Getenv("EUSEND_API_KEY")
	}
	key := strings.Trim(strings.TrimSpace(apiKey), "'")
	return NewCustomClient(defaultHTTPClient, key)
}

// NewCustomClient creates a Client with a custom *http.Client (for custom
// timeouts, proxies, etc.).
func NewCustomClient(httpClient *http.Client, apiKey string) *Client {
	if httpClient == nil {
		httpClient = defaultHTTPClient
	}
	baseURL, _ := url.Parse(defaultBaseURL)
	c := &Client{
		client:     httpClient,
		BaseURL:    baseURL,
		UserAgent:  userAgent,
		ApiKey:     apiKey,
		headers:    make(map[string]string),
		MaxRetries: DefaultMaxRetries,
	}
	c.Emails = &EmailsSvcImpl{client: c}
	c.Batch = &BatchSvcImpl{client: c}
	c.ApiKeys = &ApiKeysSvcImpl{client: c}
	c.Domains = &DomainsSvcImpl{client: c}
	c.Audiences = &AudiencesSvcImpl{client: c}
	c.ContactProperties = &ContactPropertiesSvcImpl{client: c}
	c.Topics = &TopicsSvcImpl{client: c}
	c.Templates = &TemplatesSvcImpl{client: c}
	c.Webhooks = &WebhooksSvcImpl{client: c}
	c.Broadcasts = &BroadcastsSvcImpl{client: c}
	c.Suppressions = &SuppressionsSvcImpl{client: c}
	c.Reputation = &ReputationSvcImpl{client: c}
	c.Inbound = &InboundSvcImpl{client: c}
	return c
}

// NewRequest builds an *http.Request against the API, JSON-encoding params when
// non-nil.
func (c *Client) NewRequest(ctx context.Context, method, path string, params any) (*http.Request, error) {
	u, err := c.BaseURL.Parse(path)
	if err != nil {
		return nil, err
	}

	// A *bytes.Reader body gives the request a GetBody, which is what lets do() resend it.
	var body io.Reader
	if params != nil {
		buf := new(bytes.Buffer)
		if err := json.NewEncoder(buf).Encode(params); err != nil {
			return nil, err
		}
		body = bytes.NewReader(buf.Bytes())
	}

	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	if params != nil {
		req.Header.Set("Content-Type", contentType)
	}

	for k, v := range c.headers {
		req.Header.Add(k, v)
	}
	req.Header.Set("Accept", contentType)
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Authorization", "Bearer "+c.ApiKey)
	return req, nil
}

// NewRequestWithOptions is NewRequest plus per-call options such as an
// idempotency key.
func (c *Client) NewRequestWithOptions(ctx context.Context, method, path string, params any, options Options) (*http.Request, error) {
	req, err := c.NewRequest(ctx, method, path, params)
	if err != nil {
		return nil, err
	}
	if options != nil && options.GetIdempotencyKey() != "" && method == http.MethodPost {
		req.Header.Set("Idempotency-Key", options.GetIdempotencyKey())
	}
	return req, nil
}

// Perform sends req and decodes a 2xx JSON body into ret (which may be nil).
// Non-2xx responses are converted to *Error via handleError.
func (c *Client) Perform(req *http.Request, ret any) (*http.Response, error) {
	resp, err := c.do(req)
	if err != nil {
		return nil, &Error{Message: "network request failed: the request could not be resolved", Code: CodeApplicationError}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, handleError(resp)
	}

	if resp.StatusCode != http.StatusNoContent && ret != nil {
		if err := json.NewDecoder(resp.Body).Decode(ret); err != nil && err != io.EOF {
			return resp, &Error{Message: "failed to decode response: " + err.Error(), Code: CodeApplicationError, StatusCode: resp.StatusCode}
		}
	}
	return resp, nil
}

// PerformRaw sends req and returns the raw 2xx body. Used for the endpoints that answer
// with something other than JSON (the suppression list export is CSV), where Perform's
// decode step would reject a perfectly good response.
func (c *Client) PerformRaw(req *http.Request) ([]byte, error) {
	resp, err := c.do(req)
	if err != nil {
		return nil, &Error{Message: "network request failed: the request could not be resolved", Code: CodeApplicationError}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, handleError(resp)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &Error{Message: "failed to read response: " + err.Error(), Code: CodeApplicationError, StatusCode: resp.StatusCode}
	}
	return body, nil
}

// do sends req, retrying as MaxRetries describes. The returned response's body is unread.
func (c *Client) do(req *http.Request) (*http.Response, error) {
	repeatable := req.Method == http.MethodGet || req.Header.Get("Idempotency-Key") != ""
	for attempt := 0; ; attempt++ {
		if attempt > 0 && req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			req.Body = body
		}
		canRetry := attempt < c.MaxRetries

		resp, err := c.client.Do(req)
		if err != nil {
			if canRetry && repeatable && sleepCtx(req.Context(), retryDelay(attempt, "")) {
				continue
			}
			return nil, err
		}

		if !isRetryableStatus(resp.StatusCode) || !canRetry {
			return resp, nil
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(raw))

		retry := repeatable
		if resp.StatusCode == http.StatusTooManyRequests {
			var parsed struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(raw, &parsed)
			retry = parsed.Code == CodeRateLimited
		}
		delay := retryDelay(attempt, resp.Header.Get("Retry-After"))
		if !retry || delay > maxRetryAfter || !sleepCtx(req.Context(), delay) {
			return resp, nil
		}
	}
}

func isRetryableStatus(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusInternalServerError || status >= http.StatusBadGateway
}

func retryDelay(attempt int, retryAfter string) time.Duration {
	if seconds, err := strconv.ParseFloat(retryAfter, 64); err == nil && seconds >= 0 {
		return time.Duration(seconds * float64(time.Second))
	}
	backoff := time.Duration(math.Min(float64(maxBackoff), float64(500*time.Millisecond)*math.Pow(2, float64(attempt))))
	return backoff/2 + time.Duration(mrand.Int63n(int64(backoff/2)+1))
}

// sleepCtx waits for d, returning false if ctx ends first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// newIdempotencyKey returns a random UUIDv4, so a send the SDK retries is never delivered twice.
func newIdempotencyKey() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36) + strconv.FormatInt(mrand.Int63(), 36)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// String returns a pointer to v — a convenience for optional *string fields.
func String(v string) *string { return &v }

// Bool returns a pointer to v — a convenience for optional *bool fields.
func Bool(v bool) *bool { return &v }
