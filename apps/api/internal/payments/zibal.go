package payments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	zibalOrigin          = "https://gateway.zibal.ir"
	zibalSandboxMerchant = "zibal"
	zibalResponseLimit   = 16 << 10
)

var (
	ErrZibalInput       = errors.New("invalid Zibal configuration or payment input")
	ErrZibalUnavailable = errors.New("Zibal response unavailable")
	ErrZibalMismatch    = errors.New("Zibal payment does not match the stored order")
)

type ZibalResultError struct {
	Code int
}

func (e ZibalResultError) Error() string {
	return fmt.Sprintf("Zibal API result %d", e.Code)
}

type Zibal struct {
	merchant    string
	callbackURL string
	client      *http.Client
}

// ZibalSettings registers Zibal's fixed endpoint and the only operational
// adapter allowed in this release. A production credential can be stored
// independently for later use.
func ZibalSettings(callbackURL string) ProviderSettings {
	return ProviderSettings{
		ValidMerchant: validZibalMerchant,
		PaymentURL:    zibalPaymentURL,
		SandboxGateway: func(merchant string) (Gateway, error) {
			return NewZibalSandbox(merchant, callbackURL)
		},
	}
}

func validZibalMerchant(environment, merchant string) bool {
	switch environment {
	case sandbox:
		return merchant == zibalSandboxMerchant
	case production:
		return len(merchant) > 0 && len(merchant) <= 256 && !strings.EqualFold(merchant, zibalSandboxMerchant) &&
			!strings.ContainsFunc(merchant, func(r rune) bool { return r < '!' || r > '~' })
	default:
		return false
	}
}

func NewZibalSandbox(merchant, callbackURL string) (*Zibal, error) {
	if !validZibalMerchant(sandbox, merchant) {
		return nil, ErrZibalInput
	}
	callback, err := url.Parse(callbackURL)
	if err != nil || callback.Scheme != "https" || callback.Hostname() == "" || callback.User != nil || callback.Fragment != "" {
		return nil, ErrZibalInput
	}

	return &Zibal{
		merchant:    merchant,
		callbackURL: callback.String(),
		client: &http.Client{
			Timeout:       4 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type zibalResponse struct {
	Result    int    `json:"result"`
	TrackID   int64  `json:"trackId"`
	Status    int    `json:"status"`
	Amount    int64  `json:"amount"`
	OrderID   string `json:"orderId"`
	Reference int64  `json:"refNumber"`
	PaidAt    string `json:"paidAt"`
}

// Request creates one provider session. The caller persists the track ID
// before making the session accessible and owns order-level idempotency.
func (z *Zibal) Request(ctx context.Context, orderID string, amountToman int64) (int64, error) {
	amount, err := zibalRials(orderID, amountToman)
	if err != nil {
		return 0, err
	}
	response, err := z.post(ctx, "/v1/request", struct {
		Merchant    string `json:"merchant"`
		Amount      int64  `json:"amount"`
		CallbackURL string `json:"callbackUrl"`
		OrderID     string `json:"orderId"`
	}{z.merchant, amount, z.callbackURL, orderID})
	if err != nil {
		return 0, err
	}
	if response.Result != 100 {
		return 0, ZibalResultError{response.Result}
	}
	if response.TrackID <= 0 {
		return 0, ErrZibalUnavailable
	}
	return response.TrackID, nil
}

type ZibalVerification struct {
	Verified       bool
	ProviderStatus int
	BankReference  int64
	// The provider can return an ISO timestamp without a UTC offset.
	PaidAt string
}

type zibalSessionRequest struct {
	Merchant string `json:"merchant"`
	TrackID  int64  `json:"trackId"`
}

// Inquiry returns the provider's reported status for the stored order. It
// neither verifies payment nor establishes that the session can no longer pay.
func (z *Zibal) Inquiry(ctx context.Context, trackID int64, orderID string, amountToman int64) (int, error) {
	amount, err := zibalRials(orderID, amountToman)
	if err != nil || trackID <= 0 {
		return 0, ErrZibalInput
	}
	response, err := z.inquire(ctx, zibalSessionRequest{z.merchant, trackID})
	if err != nil {
		return 0, err
	}
	return zibalReportedStatus(response, trackID, orderID, amount)
}

// Verify uses only persisted order details. A result with Verified false
// leaves the order unresolved and does not authorize releasing capacity.
func (z *Zibal) Verify(ctx context.Context, trackID int64, orderID string, amountToman int64) (ZibalVerification, error) {
	amount, err := zibalRials(orderID, amountToman)
	if err != nil || trackID <= 0 {
		return ZibalVerification{}, ErrZibalInput
	}
	input := zibalSessionRequest{z.merchant, trackID}
	response, err := z.post(ctx, "/v1/verify", input)
	if err != nil {
		return ZibalVerification{}, err
	}
	switch response.Result {
	case 100:
		return verifiedZibalOrder(response, trackID, orderID, amount)
	case 201, 202:
		verifyResult := response.Result
		response, err = z.inquire(ctx, input)
		if err != nil {
			return ZibalVerification{}, err
		}
		if verifyResult == 201 {
			return verifiedZibalOrder(response, trackID, orderID, amount)
		}
		status, err := zibalReportedStatus(response, trackID, orderID, amount)
		return ZibalVerification{ProviderStatus: status}, err
	default:
		return ZibalVerification{}, ZibalResultError{response.Result}
	}
}

func (z *Zibal) inquire(ctx context.Context, input zibalSessionRequest) (zibalResponse, error) {
	response, err := z.post(ctx, "/v1/inquiry", input)
	if err != nil {
		return zibalResponse{}, err
	}
	if response.Result != 100 {
		return zibalResponse{}, ZibalResultError{response.Result}
	}
	return response, nil
}

func zibalReportedStatus(response zibalResponse, trackID int64, orderID string, amount int64) (int, error) {
	if !response.matchesOrder(trackID, orderID, amount) {
		return 0, ErrZibalMismatch
	}
	if response.Status == 0 {
		return 0, ErrZibalUnavailable
	}
	return response.Status, nil
}

func (r zibalResponse) matchesOrder(trackID int64, orderID string, amount int64) bool {
	return r.OrderID == orderID && r.Amount == amount && (r.TrackID == 0 || r.TrackID == trackID)
}

func verifiedZibalOrder(response zibalResponse, trackID int64, orderID string, amount int64) (ZibalVerification, error) {
	if !response.matchesOrder(trackID, orderID, amount) {
		return ZibalVerification{}, ErrZibalMismatch
	}
	if response.Status != 1 || response.Reference < 0 || response.PaidAt == "" {
		return ZibalVerification{}, ErrZibalUnavailable
	}
	return ZibalVerification{
		Verified:       true,
		ProviderStatus: response.Status,
		BankReference:  response.Reference,
		PaidAt:         response.PaidAt,
	}, nil
}

func zibalRials(orderID string, amountToman int64) (int64, error) {
	if strings.TrimSpace(orderID) == "" || amountToman < 100 || amountToman > 400_000_000 {
		return 0, ErrZibalInput
	}
	return amountToman * 10, nil
}

func (z *Zibal) post(ctx context.Context, path string, input any) (zibalResponse, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return zibalResponse{}, ErrZibalInput
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, zibalOrigin+path, bytes.NewReader(body))
	if err != nil {
		return zibalResponse{}, ErrZibalInput
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := z.client.Do(request)
	if err != nil {
		return zibalResponse{}, ErrZibalUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return zibalResponse{}, ErrZibalUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, zibalResponseLimit+1))
	if err != nil || len(data) > zibalResponseLimit {
		return zibalResponse{}, ErrZibalUnavailable
	}
	var result zibalResponse
	if err := json.Unmarshal(data, &result); err != nil || result.Result == 0 {
		return zibalResponse{}, ErrZibalUnavailable
	}
	return result, nil
}

func (z *Zibal) Create(ctx context.Context, orderID string, amountToman int64) (string, error) {
	trackID, err := z.Request(ctx, orderID, amountToman)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(trackID, 10), nil
}

func (z *Zibal) PaymentURL(providerID string) (string, error) {
	return zibalPaymentURL(providerID)
}

func zibalPaymentURL(providerID string) (string, error) {
	if trackID, err := strconv.ParseInt(providerID, 10, 64); err != nil || trackID <= 0 {
		return "", ErrZibalInput
	}
	return zibalOrigin + "/start/" + providerID, nil
}

func (z *Zibal) Check(ctx context.Context, providerID, orderID string, amountToman int64) (Verification, error) {
	trackID, err := strconv.ParseInt(providerID, 10, 64)
	if err != nil {
		return Verification{}, ErrZibalInput
	}
	verified, err := z.Verify(ctx, trackID, orderID, amountToman)
	if err != nil || !verified.Verified {
		return Verification{}, err
	}
	result := Verification{Received: true, Sandbox: true}
	if verified.BankReference > 0 {
		result.BankReference = strconv.FormatInt(verified.BankReference, 10)
	}
	return result, nil
}
