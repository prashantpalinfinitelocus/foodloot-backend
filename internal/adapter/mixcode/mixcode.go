// Package mixcode talks to Coca-Cola's Mix Code system (REST v7) and offers an in-memory stand-in for development.
package mixcode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const pinPath = "/pcservices/rest/v7/pincodes/"

type Config struct {
	BaseURL       string
	ProgramID     string
	ProgramSecret string
	Timeout       time.Duration
}

// Client validates a code with GET and redeems it with PUT, using the programme's Basic credentials.
type Client struct {
	cfg  Config
	http *http.Client
}

var _ port.MixCodeGateway = (*Client)(nil)

func NewClient(cfg Config) *Client {
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout, Transport: pooledTransport()}}
}

// pooledTransport keeps connections to Mix Code open between codes, so a code does not pay for a fresh TCP and TLS
// handshake (about half a second) when traffic is steady. HTTP/2 lets concurrent codes share one connection.
func pooledTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 50
	t.MaxIdleConnsPerHost = 50
	t.IdleConnTimeout = 5 * time.Minute
	t.ForceAttemptHTTP2 = true
	return t
}

type validation struct {
	Redeemed bool `json:"redeemed"`
	Lot      struct {
		Expired bool  `json:"expired"`
		Active  *bool `json:"active"`
	} `json:"lot"`
}

// endpoint builds the pin URL. Mix Code reads transactionId and consumerId from the query string on redeem; a JSON
// body is ignored and the call fails with INVALID_TRN_ID.
func (c *Client) endpoint(code string, extra url.Values) string {
	q := url.Values{"programId": {c.cfg.ProgramID}}
	for k, v := range extra {
		q[k] = v
	}
	return c.cfg.BaseURL + pinPath + url.PathEscape(code) + ".json?" + q.Encode()
}

// Mix Code's own names for why a redeem was refused (the errorName in a 4xx body).
const (
	errAlreadyRedeemed = "ALREADY_REDEEMED"
	errInvalidInput    = "INVALID_INPUT" // not a code of this programme, or not a code at all
)

// Redeem returns a verdict for the code. An error means Mix Code could not give a trustworthy answer, so the code stays usable.
//
// It redeems straight away (one round trip, about a second on Stage) and reads the reason from Mix Code's answer when
// it refuses. Checking with a GET first doubled the wait for every valid code. Only a refusal we do not recognise falls
// back to the GET, so an expired or paused lot is still told apart from a wrong code.
func (c *Client) Redeem(ctx context.Context, code string, ref port.MixRef) (domain.CodeOutcome, error) {
	status, body, err := c.do(ctx, http.MethodPut, code, url.Values{
		"transactionId": {ref.TransactionID}, "consumerId": {ref.ConsumerID},
	})
	if err != nil {
		return "", err
	}
	switch {
	case status == http.StatusOK:
		return domain.OutcomeAccepted, nil
	case isAuthOrServerFailure(status):
		return "", fmt.Errorf("mix code redeem: unexpected status %d", status)
	}
	switch refusalName(body) {
	case errAlreadyRedeemed:
		return domain.OutcomeAlreadyRedeemed, nil
	case errInvalidInput:
		return domain.OutcomeNotFound, nil
	}
	return c.classify(ctx, code)
}

// refusalName reads errorName from a Mix Code error body; empty when the body is not one.
func refusalName(body []byte) string {
	var e struct {
		ErrorName string `json:"errorName"`
	}
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	return strings.ToUpper(e.ErrorName)
}

// classify explains a refusal we did not recognise by looking the code up. If the lookup finds a code that is
// unused and active, the refusal was a fault on their side: report an error so the code stays usable.
func (c *Client) classify(ctx context.Context, code string) (domain.CodeOutcome, error) {
	status, body, err := c.do(ctx, http.MethodGet, code, nil)
	if err != nil {
		return "", err
	}
	switch {
	case status == http.StatusOK:
	case isAuthOrServerFailure(status):
		return "", fmt.Errorf("mix code validate: unexpected status %d", status)
	default:
		return domain.OutcomeNotFound, nil
	}
	var v validation
	if err := json.Unmarshal(body, &v); err != nil {
		return "", fmt.Errorf("mix code validate: unreadable response: %w", err)
	}
	switch {
	case v.Redeemed:
		return domain.OutcomeAlreadyRedeemed, nil
	case v.Lot.Expired || (v.Lot.Active != nil && !*v.Lot.Active):
		return domain.OutcomeNotEligible, nil
	}
	return "", fmt.Errorf("mix code redeem refused a code that looks usable")
}

func isAuthOrServerFailure(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests || status >= 500
}

func (c *Client) do(ctx context.Context, method, code string, extra url.Values) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint(code, extra), nil)
	if err != nil {
		return 0, nil, err
	}
	req.SetBasicAuth(c.cfg.ProgramID, c.cfg.ProgramSecret)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("mix code %s: %w", strings.ToLower(method), err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, err
}

// Mock behaves like Mix Code for development: a code prefix selects the verdict and a code redeems only once.
//
//	INVALID*  not found     USED*  already redeemed     NOTELIG*  not part of the programme
//	DOWN*     technical failure     anything else: accepted on first use, already redeemed afterwards
type Mock struct {
	mu   sync.Mutex
	used map[string]bool
}

var _ port.MixCodeGateway = (*Mock)(nil)

func NewMock() *Mock { return &Mock{used: make(map[string]bool)} }

// WasUsed reports whether the mock accepted the code, for tests that check a code never reached Mix Code.
func (m *Mock) WasUsed(code string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.used[code]
}

func (m *Mock) Redeem(_ context.Context, code string, _ port.MixRef) (domain.CodeOutcome, error) {
	switch {
	case strings.HasPrefix(code, "DOWN"):
		return "", fmt.Errorf("mock mix code: simulated outage")
	case strings.HasPrefix(code, "INVALID"):
		return domain.OutcomeNotFound, nil
	case strings.HasPrefix(code, "USED"):
		return domain.OutcomeAlreadyRedeemed, nil
	case strings.HasPrefix(code, "NOTELIG"):
		return domain.OutcomeNotEligible, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.used[code] {
		return domain.OutcomeAlreadyRedeemed, nil
	}
	m.used[code] = true
	return domain.OutcomeAccepted, nil
}
