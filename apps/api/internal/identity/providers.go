package identity

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type SMS interface {
	Send(context.Context, string, string) error
}

type Captcha interface {
	Verify(context.Context, string) error
}

type Kavenegar struct {
	Key      string
	Template string
}

func (k Kavenegar) Send(ctx context.Context, mobile, code string) error {
	if k.Key == "" || k.Template == "" {
		return ErrUpstream
	}
	endpoint := "https://api.kavenegar.com/v1/" + url.PathEscape(k.Key) + "/verify/lookup.json"
	form := url.Values{"receptor": {mobile}, "token": {code}, "template": {k.Template}}
	var response struct {
		Return struct{ Status int } `json:"return"`
	}
	if err := providerPost(ctx, endpoint, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), &response); err != nil || response.Return.Status != 200 {
		return ErrUpstream
	}
	return nil
}

type ArCaptcha struct {
	SiteKey   string
	SecretKey string
}

func (a ArCaptcha) Verify(ctx context.Context, challenge string) error {
	if a.SiteKey == "" || a.SecretKey == "" {
		return ErrUpstream
	}
	body, err := json.Marshal(map[string]string{"site_key": a.SiteKey, "secret_key": a.SecretKey, "challenge_id": challenge})
	if err != nil {
		return ErrUpstream
	}
	var response struct {
		Success *bool `json:"success"`
	}
	if err := providerPost(ctx, "https://api.arcaptcha.ir/arcaptcha/api/verify", "application/json", bytes.NewReader(body), &response); err != nil || response.Success == nil {
		return ErrUpstream
	}
	if !*response.Success {
		return ErrCaptcha
	}
	return nil
}

var providerHTTP = &http.Client{
	Timeout:       4 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func providerPost(ctx context.Context, endpoint, contentType string, body io.Reader, destination any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return ErrUpstream
	}
	req.Header.Set("Content-Type", contentType)
	response, err := providerHTTP.Do(req)
	if err != nil {
		return ErrUpstream
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 16<<10)).Decode(destination) != nil {
		return ErrUpstream
	}
	return nil
}

type fixtureSMS struct{}

func (fixtureSMS) Send(context.Context, string, string) error { return nil }

type fixtureCaptcha string

func (f fixtureCaptcha) Verify(_ context.Context, value string) error {
	if f == "" || subtle.ConstantTimeCompare([]byte(f), []byte(value)) != 1 {
		return ErrCaptcha
	}
	return nil
}
