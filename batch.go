package eusend

import (
	"context"
	"net/http"
)

// BatchItemResult is one outcome of a batch send, positionally mapped to the
// input slice: result[i] describes params[i]. Queued items carry Id; rejected
// items carry Error and Code. Branch on `if result.Id != ""`.
type BatchItemResult struct {
	Id    string `json:"id,omitempty"`
	Error string `json:"error,omitempty"`
	Code  string `json:"code,omitempty"`
}

// BatchEmailResponse is the response from Batch.Send.
type BatchEmailResponse struct {
	Data []BatchItemResult `json:"data"`
}

// BatchSendOptions carries per-call options for Batch.SendWithOptions.
type BatchSendOptions struct {
	// IdempotencyKey makes a batch safe to retry. It is applied per item by
	// position, so a retry must keep the items in the same order. When empty (and
	// Client.MaxRetries > 0) the SDK generates one per call, which covers its own retries.
	IdempotencyKey string `json:"-"`
}

// GetIdempotencyKey implements the Options interface.
func (o BatchSendOptions) GetIdempotencyKey() string { return o.IdempotencyKey }

// BatchSvc is the /emails/batch API.
type BatchSvc interface {
	Send(params []*SendEmailRequest) (*BatchEmailResponse, error)
	SendWithContext(ctx context.Context, params []*SendEmailRequest) (*BatchEmailResponse, error)
	SendWithOptions(ctx context.Context, params []*SendEmailRequest, options *BatchSendOptions) (*BatchEmailResponse, error)
}

type BatchSvcImpl struct{ client *Client }

// Send sends up to 100 emails in a single request. Attachments and scheduling
// are not supported on the batch endpoint and are stripped from each item —
// send those individually via Emails.Send. A failed item never fails the whole
// batch; branch on the presence of Id per returned result.
func (s *BatchSvcImpl) Send(params []*SendEmailRequest) (*BatchEmailResponse, error) {
	return s.SendWithContext(context.Background(), params)
}

func (s *BatchSvcImpl) SendWithContext(ctx context.Context, params []*SendEmailRequest) (*BatchEmailResponse, error) {
	return s.SendWithOptions(ctx, params, nil)
}

func (s *BatchSvcImpl) SendWithOptions(ctx context.Context, params []*SendEmailRequest, options *BatchSendOptions) (*BatchEmailResponse, error) {
	// Strip fields the batch endpoint rejects, without mutating the caller's structs.
	payload := make([]SendEmailRequest, len(params))
	for i, p := range params {
		item := *p
		item.Attachments = nil
		item.ScheduledAt = ""
		payload[i] = item
	}

	opts := BatchSendOptions{}
	if options != nil {
		opts = *options
	}
	if opts.IdempotencyKey == "" && s.client.MaxRetries > 0 {
		opts.IdempotencyKey = newIdempotencyKey()
	}
	req, err := s.client.NewRequestWithOptions(ctx, http.MethodPost, "emails/batch", payload, opts)
	if err != nil {
		return nil, ErrFailedToCreateRequest
	}
	resp := new(BatchEmailResponse)
	if _, err := s.client.Perform(req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}
