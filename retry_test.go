package eusend

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type seenRequest struct {
	method, path, key, body string
}

// scriptedServer answers with the queued handlers in order, then 200 {"id":"em_1"}.
func scriptedServer(t *testing.T, script ...http.HandlerFunc) (*Client, *[]seenRequest) {
	t.Helper()
	var mu sync.Mutex
	seen := []seenRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, seenRequest{r.Method, r.URL.Path, r.Header.Get("Idempotency-Key"), string(raw)})
		var next http.HandlerFunc
		if len(script) > 0 {
			next, script = script[0], script[1:]
		}
		mu.Unlock()
		if next != nil {
			next(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"em_1"}`))
	}))
	t.Cleanup(srv.Close)
	c := NewClient("eu_test_key")
	c.BaseURL, _ = c.BaseURL.Parse(srv.URL + "/")
	return c, &seen
}

func respond(status int, code, retryAfter string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":"nope","code":"` + code + `"}`))
	}
}

var testSend = &SendEmailRequest{From: "a@example.com", To: []string{"b@example.com"}, Subject: "Hi", Text: "Hi"}

func TestRetryRateLimitedHonoursRetryAfter(t *testing.T) {
	c, seen := scriptedServer(t, respond(429, CodeRateLimited, "1"))
	started := time.Now()
	if _, err := c.Emails.Get("em_1"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(*seen) != 2 {
		t.Fatalf("requests = %d, want 2", len(*seen))
	}
	if time.Since(started) < 950*time.Millisecond {
		t.Fatalf("retried after %v, want >= 1s", time.Since(started))
	}
}

func TestRetrySendKeepsOneGeneratedKeyAndBody(t *testing.T) {
	c, seen := scriptedServer(t, respond(503, CodeInternalError, "0"), respond(429, CodeRateLimited, "0"))
	res, err := c.Emails.Send(testSend)
	if err != nil || res.Id != "em_1" {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if len(*seen) != 3 {
		t.Fatalf("requests = %d, want 3", len(*seen))
	}
	first := (*seen)[0]
	if len(first.key) != 36 {
		t.Fatalf("generated key = %q", first.key)
	}
	for _, r := range *seen {
		if r.key != first.key || r.body != first.body || r.body == "" {
			t.Fatalf("retry changed key or body: %+v vs %+v", r, first)
		}
	}
}

func TestEachSendGetsItsOwnKey(t *testing.T) {
	c, seen := scriptedServer(t)
	_, _ = c.Emails.Send(testSend)
	_, _ = c.Batch.Send([]*SendEmailRequest{testSend})
	if (*seen)[0].key == "" || (*seen)[0].key == (*seen)[1].key {
		t.Fatalf("keys = %q, %q", (*seen)[0].key, (*seen)[1].key)
	}
}

func TestNoRetryOn5xxForPostWithoutKey(t *testing.T) {
	c, seen := scriptedServer(t, respond(503, CodeInternalError, ""))
	_, err := c.Domains.Create(&CreateDomainRequest{Name: "example.com"})
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 503 {
		t.Fatalf("err = %v", err)
	}
	if len(*seen) != 1 {
		t.Fatalf("requests = %d, want 1", len(*seen))
	}
}

func TestNoRetryOnQuota429(t *testing.T) {
	c, seen := scriptedServer(t, respond(429, CodeMonthlyLimitExceeded, ""))
	_, err := c.Emails.Send(testSend)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeMonthlyLimitExceeded {
		t.Fatalf("err = %v", err)
	}
	if len(*seen) != 1 {
		t.Fatalf("requests = %d, want 1", len(*seen))
	}
}

func TestLongRetryAfterReturnsTheError(t *testing.T) {
	c, seen := scriptedServer(t, respond(429, CodeRateLimited, "300"))
	_, err := c.Emails.Get("em_1")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.RetryAfter != "300" {
		t.Fatalf("err = %#v", err)
	}
	if len(*seen) != 1 {
		t.Fatalf("requests = %d, want 1", len(*seen))
	}
}

func TestGivesUpAfterMaxRetries(t *testing.T) {
	rl := respond(429, CodeRateLimited, "0")
	c, seen := scriptedServer(t, rl, rl, rl, rl)
	_, err := c.Emails.Get("em_1")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeRateLimited {
		t.Fatalf("err = %v", err)
	}
	if len(*seen) != 3 {
		t.Fatalf("requests = %d, want 3", len(*seen))
	}
}

func TestMaxRetriesZeroDisablesRetriesAndKeys(t *testing.T) {
	c, seen := scriptedServer(t, respond(429, CodeRateLimited, "0"))
	c.MaxRetries = 0
	_, _ = c.Emails.Send(testSend)
	if len(*seen) != 1 || (*seen)[0].key != "" {
		t.Fatalf("seen = %+v", *seen)
	}
}

func TestRetryStopsWhenContextEnds(t *testing.T) {
	c, seen := scriptedServer(t, respond(429, CodeRateLimited, "30"))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := c.Emails.GetWithContext(ctx, "em_1")
	if err == nil || time.Since(started) > 2*time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(started))
	}
	if len(*seen) != 1 {
		t.Fatalf("requests = %d, want 1", len(*seen))
	}
}
