package sms

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrUnavailable = errors.New("SMS provider unavailable")

type Kavenegar struct {
	Key         string
	OTPTemplate string
	Sender      string
}

var providerHTTP = &http.Client{
	Timeout:       4 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type providerEntry struct {
	ID   int64 `json:"messageid"`
	Date int64 `json:"date"`
}

// Send implements the synchronous OTP transport used by identity.
func (k Kavenegar) Send(ctx context.Context, mobile, code string) error {
	return k.sendOTP(ctx, mobile, code, providerHTTP)
}

func (k Kavenegar) sendOTP(ctx context.Context, mobile, code string, client *http.Client) error {
	if k.OTPTemplate == "" {
		return ErrUnavailable
	}
	_, err := k.post(ctx, "verify/lookup.json", url.Values{
		"receptor": {mobile}, "token": {code}, "template": {k.OTPTemplate},
	}, client)
	return err
}

func (k Kavenegar) SendEvent(ctx context.Context, localID int64, mobile, body string) (time.Time, error) {
	return k.sendEvent(ctx, localID, mobile, body, providerHTTP)
}

func (k Kavenegar) sendEvent(ctx context.Context, localID int64, mobile, body string, client *http.Client) (time.Time, error) {
	if localID < 1 || k.Sender == "" {
		return time.Time{}, ErrUnavailable
	}
	entries, err := k.post(ctx, "sms/send.json", url.Values{
		"receptor": {mobile}, "sender": {k.Sender}, "message": {body}, "localid": {strconv.FormatInt(localID, 10)},
	}, client)
	if err != nil || len(entries) != 1 || entries[0].ID < 1 || entries[0].Date < 1 {
		return time.Time{}, ErrUnavailable
	}
	// The provider returns the original record when localid is replayed.
	return time.Unix(entries[0].Date, 0).UTC(), nil
}

func (k Kavenegar) post(ctx context.Context, path string, form url.Values, client *http.Client) ([]providerEntry, error) {
	if k.Key == "" {
		return nil, ErrUnavailable
	}
	endpoint := "https://api.kavenegar.com/v1/" + url.PathEscape(k.Key) + "/" + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.Do(req)
	if err != nil {
		// The raw error may contain the URL with the API key.
		return nil, ErrUnavailable
	}
	defer response.Body.Close()
	var result struct {
		Return  struct{ Status int } `json:"return"`
		Entries []providerEntry      `json:"entries"`
	}
	if response.StatusCode != http.StatusOK ||
		json.NewDecoder(io.LimitReader(response.Body, 16<<10)).Decode(&result) != nil || result.Return.Status != 200 {
		return nil, ErrUnavailable
	}
	return result.Entries, nil
}
