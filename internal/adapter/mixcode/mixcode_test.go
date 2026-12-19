package mixcode

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// Mix Code reads transactionId and consumerId from the query string on redeem.
func TestRedeemSendsTransactionInQuery(t *testing.T) {
	var putQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "prog" || p != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPut {
			putQuery = r.URL.RawQuery
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c := NewClient(Config{BaseURL: srv.URL, ProgramID: "prog", ProgramSecret: "secret"})
	got, err := c.Redeem(context.Background(), "ABC1234567", port.MixRef{TransactionID: "tx-1", ConsumerID: "user-1"})
	if err != nil || got != domain.OutcomeAccepted {
		t.Fatalf("got %v, %v; want accepted", got, err)
	}
	for _, want := range []string{"programId=prog", "transactionId=tx-1", "consumerId=user-1"} {
		if !contains(putQuery, want) {
			t.Errorf("PUT query %q is missing %q", putQuery, want)
		}
	}
}

func TestRedeemMapsVerdicts(t *testing.T) {
	cases := []struct {
		name       string
		putStatus  int
		putBody    string
		getStatus  int
		get        string
		want       domain.CodeOutcome
		wantErr    bool
		wantGetHit bool
	}{
		{"accepted in one call", 200, `{}`, 0, "", domain.OutcomeAccepted, false, false},
		{"already redeemed", 400, `{"errorName":"ALREADY_REDEEMED"}`, 0, "", domain.OutcomeAlreadyRedeemed, false, false},
		{"not a code of this programme", 400, `{"errorName":"INVALID_INPUT"}`, 0, "", domain.OutcomeNotFound, false, false},
		{"auth failure keeps the code usable", 403, `{}`, 0, "", "", true, false},
		{"server failure keeps the code usable", 502, `{}`, 0, "", "", true, false},
		{"unknown refusal, lot expired", 400, `{"errorName":"LOT_EXPIRED"}`, 200, `{"lot":{"expired":true}}`, domain.OutcomeNotEligible, false, true},
		{"unknown refusal, lot paused", 400, `{"errorName":"X"}`, 200, `{"lot":{"active":false}}`, domain.OutcomeNotEligible, false, true},
		{"unknown refusal, already redeemed", 400, `{}`, 200, `{"redeemed":true}`, domain.OutcomeAlreadyRedeemed, false, true},
		{"unknown refusal, lookup finds nothing", 400, `{}`, 404, `{}`, domain.OutcomeNotFound, false, true},
		{"unknown refusal on a usable code is an error", 400, `{}`, 200, `{"redeemed":false}`, "", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			getHit := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					getHit = true
					w.WriteHeader(tc.getStatus)
					_, _ = w.Write([]byte(tc.get))
					return
				}
				w.WriteHeader(tc.putStatus)
				_, _ = w.Write([]byte(tc.putBody))
			}))
			defer srv.Close()
			c := NewClient(Config{BaseURL: srv.URL, ProgramID: "p", ProgramSecret: "s"})
			got, err := c.Redeem(context.Background(), "ABC1234567", port.MixRef{TransactionID: "t", ConsumerID: "u"})
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("got %q, %v; want %q (err=%v)", got, err, tc.want, tc.wantErr)
			}
			if getHit != tc.wantGetHit {
				t.Errorf("GET lookup used = %v, want %v", getHit, tc.wantGetHit)
			}
		})
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
