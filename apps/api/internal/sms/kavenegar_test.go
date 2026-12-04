package sms

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestKavenegarOTPAndEventRequests(t *testing.T) {
	adapter := Kavenegar{Key: "synthetic-token", OTPTemplate: "fixture-otp", Sender: "10000000"}
	const mobile = "09000000381"
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.Scheme != "https" || req.URL.Host != "api.kavenegar.com" ||
			req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || req.URL.RawQuery != "" {
			t.Fatal("invalid provider transport")
		}
		if err := req.ParseForm(); err != nil || req.PostForm.Get("receptor") != mobile {
			t.Fatal("invalid provider form")
		}
		switch req.URL.Path {
		case "/v1/synthetic-token/verify/lookup.json":
			if req.PostForm.Get("template") != "fixture-otp" || req.PostForm.Get("token") != "123456" || len(req.PostForm) != 3 {
				t.Fatal("unexpected OTP form")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"return":{"status":200}}`))}, nil
		case "/v1/synthetic-token/sms/send.json":
			if req.PostForm.Get("localid") != "42" || req.PostForm.Get("sender") != "10000000" ||
				req.PostForm.Get("message") != "Synthetic reminder" || len(req.PostForm) != 4 {
				t.Fatal("unexpected event form")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
				`{"return":{"status":200},"entries":[{"messageid":81,"date":1796305314}]}`))}, nil
		default:
			t.Fatal("unexpected provider endpoint")
			return nil, nil
		}
	})}
	if err := adapter.sendOTP(t.Context(), mobile, "123456", client); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		sent, err := adapter.sendEvent(t.Context(), 42, mobile, "Synthetic reminder", client)
		if err != nil || !sent.Equal(time.Unix(1796305314, 0)) {
			t.Fatalf("unexpected provider acceptance: %v / %v", sent, err)
		}
	}
}

func TestKavenegarErrorsRedacted(t *testing.T) {
	adapter := Kavenegar{Key: "synthetic-token", Sender: "10000000"}
	for _, test := range []struct {
		name, body string
		status     int
		networkErr error
	}{
		{name: "timeout", networkErr: errors.New("synthetic-token request timed out")},
		{name: "HTTP failure", status: 503, body: "synthetic-token"},
		{name: "provider denial", status: 200, body: `{"return":{"status":418, "message":"synthetic-token"}}`},
		{name: "malformed body", status: 200, body: "synthetic-token"},
		{name: "missing acceptance record", status: 200, body: `{"return":{"status":200},"entries":[]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				if test.networkErr != nil {
					return nil, test.networkErr
				}
				return &http.Response{StatusCode: test.status, Body: io.NopCloser(strings.NewReader(test.body))}, nil
			})}
			sent, err := adapter.sendEvent(t.Context(), 42, "09000000381", "Synthetic reminder", client)
			if !sent.IsZero() || err != ErrUnavailable {
				t.Fatal("failure did not return the redacted provider error")
			}
		})
	}
}
