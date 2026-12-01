package eusend

import (
	"context"
	"net/http"
)

// CreateWebhookRequest is the request object for Webhooks.Create. Events are
// email.sent, email.delivered, email.delivery_delayed, email.bounced,
// email.complained, email.opened, email.clicked, email.failed, email.suppressed,
// email.received, contact.unsubscribed and account.reputation_changed; pass
// Events []string{"*"} to subscribe to every event.
type CreateWebhookRequest struct {
	Url    string   `json:"url"`
	Events []string `json:"events"`
}

// UpdateWebhookRequest updates a webhook. Nil/empty fields are left unchanged.
type UpdateWebhookRequest struct {
	Url    *string  `json:"url,omitempty"`
	Events []string `json:"events,omitempty"`
	// Enabled set to false pauses the endpoint; true re-enables a paused or
	// auto-disabled one.
	Enabled *bool `json:"enabled,omitempty"`
}

// WebhookDelivery is one delivery attempt of a webhook event.
type WebhookDelivery struct {
	Id             string         `json:"id"`
	WebhookId      string         `json:"webhookId"`
	EmailId        string         `json:"emailId"`
	EventType      string         `json:"eventType"`
	Payload        map[string]any `json:"payload"`
	Status         string         `json:"status"`
	ResponseStatus int            `json:"responseStatus"`
	Attempts       int            `json:"attempts"`
	CreatedAt      string         `json:"createdAt"`
	LastAttemptAt  string         `json:"lastAttemptAt"`
}

// Webhook is a webhook subscription. Secret is populated only by Create and RotateSecret;
// Deliveries only by Get.
type Webhook struct {
	Id     string   `json:"id"`
	Url    string   `json:"url"`
	Events []string `json:"events"`
	Secret string   `json:"secret,omitempty"`
	// DisabledAt is set when the endpoint stopped receiving events; nil while active.
	DisabledAt *string `json:"disabledAt"`
	// DisabledReason is "failing" after three days of failed deliveries, "manual" when paused.
	DisabledReason *string           `json:"disabledReason"`
	CreatedAt      string            `json:"createdAt"`
	Deliveries     []WebhookDelivery `json:"deliveries,omitempty"`
}

// WebhookSecretResponse is returned by Webhooks.GetSecret.
type WebhookSecretResponse struct {
	Secret string `json:"secret"`
}

// WebhookTestResponse is returned by Webhooks.Test.
type WebhookTestResponse struct {
	// Id of the test delivery, as it appears in the webhook's deliveries.
	Id string `json:"id"`
}

// WebhooksSvc is the /webhooks API.
type WebhooksSvc interface {
	Create(params *CreateWebhookRequest) (*Webhook, error)
	CreateWithContext(ctx context.Context, params *CreateWebhookRequest) (*Webhook, error)
	List() ([]Webhook, error)
	ListWithContext(ctx context.Context) ([]Webhook, error)
	Get(webhookId string) (*Webhook, error)
	GetWithContext(ctx context.Context, webhookId string) (*Webhook, error)
	Update(webhookId string, params *UpdateWebhookRequest) (*Webhook, error)
	UpdateWithContext(ctx context.Context, webhookId string, params *UpdateWebhookRequest) (*Webhook, error)
	Test(webhookId string) (*WebhookTestResponse, error)
	TestWithContext(ctx context.Context, webhookId string) (*WebhookTestResponse, error)
	GetSecret(webhookId string) (*WebhookSecretResponse, error)
	GetSecretWithContext(ctx context.Context, webhookId string) (*WebhookSecretResponse, error)
	RotateSecret(webhookId string) (*Webhook, error)
	RotateSecretWithContext(ctx context.Context, webhookId string) (*Webhook, error)
	Remove(webhookId string) (*GenericResponse, error)
	RemoveWithContext(ctx context.Context, webhookId string) (*GenericResponse, error)
}

type WebhooksSvcImpl struct{ client *Client }

func (s *WebhooksSvcImpl) Create(params *CreateWebhookRequest) (*Webhook, error) {
	return s.CreateWithContext(context.Background(), params)
}

func (s *WebhooksSvcImpl) CreateWithContext(ctx context.Context, params *CreateWebhookRequest) (*Webhook, error) {
	req, err := s.client.NewRequest(ctx, http.MethodPost, "webhooks", params)
	if err != nil {
		return nil, ErrFailedToCreateRequest
	}
	resp := new(Webhook)
	if _, err := s.client.Perform(req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (s *WebhooksSvcImpl) List() ([]Webhook, error) {
	return s.ListWithContext(context.Background())
}

func (s *WebhooksSvcImpl) ListWithContext(ctx context.Context) ([]Webhook, error) {
	req, err := s.client.NewRequest(ctx, http.MethodGet, "webhooks", nil)
	if err != nil {
		return nil, ErrFailedToCreateRequest
	}
	var resp struct {
		Data []Webhook `json:"data"`
	}
	if _, err := s.client.Perform(req, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

func (s *WebhooksSvcImpl) Get(webhookId string) (*Webhook, error) {
	return s.GetWithContext(context.Background(), webhookId)
}

func (s *WebhooksSvcImpl) GetWithContext(ctx context.Context, webhookId string) (*Webhook, error) {
	req, err := s.client.NewRequest(ctx, http.MethodGet, "webhooks/"+webhookId, nil)
	if err != nil {
		return nil, ErrFailedToCreateRequest
	}
	resp := new(Webhook)
	if _, err := s.client.Perform(req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (s *WebhooksSvcImpl) Update(webhookId string, params *UpdateWebhookRequest) (*Webhook, error) {
	return s.UpdateWithContext(context.Background(), webhookId, params)
}

func (s *WebhooksSvcImpl) UpdateWithContext(ctx context.Context, webhookId string, params *UpdateWebhookRequest) (*Webhook, error) {
	req, err := s.client.NewRequest(ctx, http.MethodPatch, "webhooks/"+webhookId, params)
	if err != nil {
		return nil, ErrFailedToCreateRequest
	}
	resp := new(Webhook)
	if _, err := s.client.Perform(req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// Test sends one signed webhook.test event to the endpoint. Works on a disabled endpoint.
func (s *WebhooksSvcImpl) Test(webhookId string) (*WebhookTestResponse, error) {
	return s.TestWithContext(context.Background(), webhookId)
}

func (s *WebhooksSvcImpl) TestWithContext(ctx context.Context, webhookId string) (*WebhookTestResponse, error) {
	req, err := s.client.NewRequest(ctx, http.MethodPost, "webhooks/"+webhookId+"/test", nil)
	if err != nil {
		return nil, ErrFailedToCreateRequest
	}
	resp := new(WebhookTestResponse)
	if _, err := s.client.Perform(req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (s *WebhooksSvcImpl) GetSecret(webhookId string) (*WebhookSecretResponse, error) {
	return s.GetSecretWithContext(context.Background(), webhookId)
}

// GetSecretWithContext returns the endpoint's current signing secret.
func (s *WebhooksSvcImpl) GetSecretWithContext(ctx context.Context, webhookId string) (*WebhookSecretResponse, error) {
	req, err := s.client.NewRequest(ctx, http.MethodGet, "webhooks/"+webhookId+"/secret", nil)
	if err != nil {
		return nil, ErrFailedToCreateRequest
	}
	resp := new(WebhookSecretResponse)
	if _, err := s.client.Perform(req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (s *WebhooksSvcImpl) RotateSecret(webhookId string) (*Webhook, error) {
	return s.RotateSecretWithContext(context.Background(), webhookId)
}

// RotateSecretWithContext replaces the signing secret and returns the webhook with the new
// Secret. It takes effect immediately: the previous secret stops verifying.
func (s *WebhooksSvcImpl) RotateSecretWithContext(ctx context.Context, webhookId string) (*Webhook, error) {
	req, err := s.client.NewRequest(ctx, http.MethodPost, "webhooks/"+webhookId+"/rotate-secret", nil)
	if err != nil {
		return nil, ErrFailedToCreateRequest
	}
	resp := new(Webhook)
	if _, err := s.client.Perform(req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (s *WebhooksSvcImpl) Remove(webhookId string) (*GenericResponse, error) {
	return s.RemoveWithContext(context.Background(), webhookId)
}

func (s *WebhooksSvcImpl) RemoveWithContext(ctx context.Context, webhookId string) (*GenericResponse, error) {
	req, err := s.client.NewRequest(ctx, http.MethodDelete, "webhooks/"+webhookId, nil)
	if err != nil {
		return nil, ErrFailedToCreateRequest
	}
	resp := new(GenericResponse)
	if _, err := s.client.Perform(req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}
