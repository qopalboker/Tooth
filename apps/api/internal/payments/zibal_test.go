package payments

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

const (
	callbackFixture = "https://example.invalid/api/v1/integrations/zibal/callback"
	orderFixture    = "synthetic-order"
	trackFixture    = int64(15966442233311)
	depositFixture  = int64(200_000)
	paidFixture     = `{"result":100,"status":1,"amount":2000000,"orderId":"synthetic-order","refNumber":12312,"paidAt":"2026-12-03T08:30:00+03:30"}`
)

type zibalTransport func(*http.Request) (*http.Response, error)

func (transport zibalTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func mockZibal(t *testing.T, roundTrip zibalTransport) *Zibal {
	t.Helper()
	zibal, err := NewZibalSandbox(zibalSandboxMerchant, callbackFixture)
	if err != nil {
		t.Fatal(err)
	}
	zibal.client.Transport = roundTrip
	return zibal
}

func zibalReply(status int, content string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(content))}
}

func TestZibalMerchantIsolation(t *testing.T) {
	for _, sample := range []struct {
		environment string
		merchant    string
		allowed     bool
	}{
		{"development", "zibal", true},
		{"test", "zibal", true},
		{"staging", "zibal", true},
		{"production", "synthetic-production-config", true},
		{"production", "zibal", false},
		{"production", "ZIBAL", false},
		{"staging", "synthetic-production-config", false},
		{"production", "", false},
		{"unknown", "zibal", false},
	} {
		environment := sample.environment
		if environment == "development" || environment == "test" || environment == "staging" {
			environment = sandbox
		}
		allowed := validZibalMerchant(environment, sample.merchant)
		if sample.allowed != allowed {
			t.Errorf("environment %s expected allowed %t, observed %t", sample.environment, sample.allowed, allowed)
		}
	}
}

func TestZibalRequestSendsRials(t *testing.T) {
	calls := 0
	zibal := mockZibal(t, func(request *http.Request) (*http.Response, error) {
		calls++
		if request.Method != http.MethodPost || request.URL.String() != zibalOrigin+"/v1/request" ||
			request.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("unexpected request %s %s", request.Method, request.URL)
		}
		var body struct {
			Merchant    string `json:"merchant"`
			Amount      int64  `json:"amount"`
			CallbackURL string `json:"callbackUrl"`
			OrderID     string `json:"orderId"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Amount != 2_000_000 || body.Merchant != "zibal" || body.OrderID != orderFixture || body.CallbackURL != callbackFixture {
			t.Fatal("request did not match the stored order")
		}
		return zibalReply(http.StatusOK, `{"result":100,"trackId":15966442233311}`), nil
	})
	id, err := zibal.Request(context.Background(), orderFixture, depositFixture)
	if err != nil || id != trackFixture || calls != 1 {
		t.Fatalf("request returned track ID %d, error %v, calls %d", id, err, calls)
	}
}

func TestZibalVerifyRecovery(t *testing.T) {
	steps := []struct{ path, result string }{
		{"/v1/verify", `{"result":202}`},
		{"/v1/inquiry", `{"result":100,"status":-1,"amount":2000000,"orderId":"synthetic-order"}`},
		{"/v1/verify", paidFixture},
		{"/v1/verify", `{"result":201}`},
		{"/v1/inquiry", paidFixture},
	}
	zibal := mockZibal(t, func(request *http.Request) (*http.Response, error) {
		if len(steps) == 0 || request.URL.Path != steps[0].path {
			t.Fatalf("unexpected payment operation %s", request.URL.Path)
		}
		var body struct {
			Merchant string `json:"merchant"`
			TrackID  int64  `json:"trackId"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Merchant != "zibal" || body.TrackID != trackFixture {
			t.Fatal("payment operation did not use the stored track ID")
		}
		reply := zibalReply(http.StatusOK, steps[0].result)
		steps = steps[1:]
		return reply, nil
	})
	ctx := context.Background()
	pending, err := zibal.Verify(ctx, trackFixture, orderFixture, depositFixture)
	if err != nil || pending.Verified || pending.ProviderStatus != -1 {
		t.Fatalf("unpaid session returned %+v, %v", pending, err)
	}
	first, err := zibal.Verify(ctx, trackFixture, orderFixture, depositFixture)
	if err != nil || !first.Verified || first.BankReference != 12312 {
		t.Fatalf("paid session returned %+v, %v", first, err)
	}
	repeated, err := zibal.Verify(ctx, trackFixture, orderFixture, depositFixture)
	if err != nil || repeated != first || len(steps) != 0 {
		t.Fatalf("already verified session returned %+v, %v", repeated, err)
	}
}

func TestZibalInquiryReportsStatusWithoutVerify(t *testing.T) {
	for _, sample := range []struct {
		name        string
		reply       string
		status      int
		expectedErr error
	}{
		{"awaiting payment", strings.Replace(paidFixture, `"status":1`, `"status":-1`, 1), -1, nil},
		{"paid but unverified", strings.Replace(paidFixture, `"status":1`, `"status":2`, 1), 2, nil},
		{"reported as verified", paidFixture, 1, nil},
		{"missing status", strings.Replace(paidFixture, `"status":1,`, "", 1), 0, ErrZibalUnavailable},
		{"different order", strings.Replace(paidFixture, orderFixture, "another-order", 1), 0, ErrZibalMismatch},
		{"different amount", strings.Replace(paidFixture, "2000000", "200000", 1), 0, ErrZibalMismatch},
		{"unknown track ID", `{"result":203}`, 0, ZibalResultError{Code: 203}},
	} {
		t.Run(sample.name, func(t *testing.T) {
			calls := 0
			zibal := mockZibal(t, func(request *http.Request) (*http.Response, error) {
				calls++
				if request.Method != http.MethodPost || request.URL.Path != "/v1/inquiry" {
					t.Fatalf("unexpected payment operation %s %s", request.Method, request.URL.Path)
				}
				var body zibalSessionRequest
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.Merchant != "zibal" || body.TrackID != trackFixture {
					t.Fatal("inquiry did not use the stored track ID")
				}
				return zibalReply(http.StatusOK, sample.reply), nil
			})
			status, err := zibal.Inquiry(context.Background(), trackFixture, orderFixture, depositFixture)
			if status != sample.status || !errors.Is(err, sample.expectedErr) || calls != 1 {
				t.Fatalf("inquiry returned status %d, error %v, calls %d", status, err, calls)
			}
		})
	}
}

func TestZibalVerifyRejectsMismatchedOrIncompleteResult(t *testing.T) {
	for _, sample := range []struct {
		name        string
		reply       string
		expectedErr error
	}{
		{"amount", strings.Replace(paidFixture, "2000000", "200000", 1), ErrZibalMismatch},
		{"order", strings.Replace(paidFixture, orderFixture, "another-order", 1), ErrZibalMismatch},
		{"track", strings.Replace(paidFixture, `"result":100`, `"trackId":42,"result":100`, 1), ErrZibalMismatch},
		{"unverified status", strings.Replace(paidFixture, `"status":1`, `"status":2`, 1), ErrZibalUnavailable},
		{"negative bank reference", strings.Replace(paidFixture, "12312", "-1", 1), ErrZibalUnavailable},
		{"invalid JSON", paidFixture + " trailing data", ErrZibalUnavailable},
	} {
		t.Run(sample.name, func(t *testing.T) {
			zibal := mockZibal(t, func(*http.Request) (*http.Response, error) {
				return zibalReply(http.StatusOK, sample.reply), nil
			})
			result, err := zibal.Verify(context.Background(), trackFixture, orderFixture, depositFixture)
			if result.Verified || !errors.Is(err, sample.expectedErr) {
				t.Fatalf("received %+v, error %v", result, err)
			}
		})
	}
}

func TestZibalTransportErrorsLeavePaymentUnresolved(t *testing.T) {
	for _, sample := range []struct {
		name      string
		roundTrip zibalTransport
	}{
		{"timeout", func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded }},
		{"server error", func(*http.Request) (*http.Response, error) {
			return zibalReply(http.StatusBadGateway, paidFixture), nil
		}},
		{"oversized body", func(*http.Request) (*http.Response, error) {
			return zibalReply(http.StatusOK, paidFixture+strings.Repeat(" ", zibalResponseLimit)), nil
		}},
		{"redirect", func(*http.Request) (*http.Response, error) {
			response := zibalReply(http.StatusTemporaryRedirect, "")
			response.Header = http.Header{"Location": {"https://example.invalid/unexpected"}}
			return response, nil
		}},
	} {
		t.Run(sample.name, func(t *testing.T) {
			calls := 0
			zibal := mockZibal(t, func(request *http.Request) (*http.Response, error) {
				calls++
				return sample.roundTrip(request)
			})
			result, err := zibal.Verify(context.Background(), trackFixture, orderFixture, depositFixture)
			if result.Verified || !errors.Is(err, ErrZibalUnavailable) || calls != 1 {
				t.Fatalf("received %+v, error %v, for %d calls", result, err, calls)
			}
		})
	}
}

func TestZibalSandboxAcceptsVerifiedOrderWithoutBankReference(t *testing.T) {
	z := mockZibal(t, func(*http.Request) (*http.Response, error) {
		return zibalReply(http.StatusOK, strings.Replace(paidFixture, "12312", "null", 1)), nil
	})
	outcome, err := z.Check(context.Background(), strconv.FormatInt(trackFixture, 10), orderFixture, depositFixture)
	if err != nil || !outcome.Received || !outcome.Sandbox || outcome.BankReference != "" {
		t.Fatalf("unexpected sandbox outcome: %+v, %v", outcome, err)
	}
	if _, err := NewZibalSandbox("synthetic-live-credential", callbackFixture); !errors.Is(err, ErrZibalInput) {
		t.Fatal("the sole runtime Zibal adapter accepted a non-sandbox merchant")
	}
}
