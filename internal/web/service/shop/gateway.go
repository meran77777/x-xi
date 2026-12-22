package shop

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
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// The gateways are asked for the result, so the panel needs no public address of its own.
var (
	zarinpalAPI = "https://payment.zarinpal.com/pg"
	cryptoAPI   = "https://api.nowpayments.io/v1"
)

// zarinpalLifetime outlasts the gateway's own payment page; later answers cannot change.
const zarinpalLifetime = 2 * time.Hour

var errGatewayRefused = errors.New("the payment gateway refused the request")

func callGateway(ctx context.Context, method, address string, header map[string]string, body, out any) error {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for name, value := range header {
		req.Header.Set(name, value)
	}
	resp, err := (&service.SettingService{}).NewProxiedHTTPClient(20 * time.Second).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%w: HTTP %d", errGatewayRefused, resp.StatusCode)
	}
	return nil
}

// zarinpalAnswer: the gateway sends "data" and "errors" as an object or as an empty list.
type zarinpalAnswer struct {
	Data   json.RawMessage `json:"data"`
	Errors json.RawMessage `json:"errors"`
}

type zarinpalData struct {
	Code      int    `json:"code"`
	Authority string `json:"authority"`
	Message   string `json:"message"`
}

func zarinpalCall(ctx context.Context, action string, body map[string]any) (zarinpalData, error) {
	var answer zarinpalAnswer
	if err := callGateway(ctx, http.MethodPost, zarinpalAPI+"/v4/payment/"+action+".json", nil, body, &answer); err != nil {
		return zarinpalData{}, err
	}
	var data, failure zarinpalData
	_ = json.Unmarshal(answer.Data, &data)
	_ = json.Unmarshal(answer.Errors, &failure)
	if data.Code == 0 {
		data = failure
	}
	return data, nil
}

// openGateway asks the gateway for a payment page or address and stores it on the payment.
func openGateway(ctx context.Context, bot *model.ShopBot, payment *model.ShopPayment) error {
	if payment.Reference != "" {
		return nil
	}
	description := fmt.Sprintf("%s #%d", bot.Name, payment.Id)
	switch payment.Method {
	case model.ShopPayZarinpal:
		data, err := zarinpalCall(ctx, "request", map[string]any{
			"merchant_id": bot.ZarinpalKey, "amount": payment.Amount, "currency": "IRT", "description": description,
			"callback_url": bot.ZarinpalCallback, "metadata": map[string]string{"order_id": strconv.FormatInt(payment.Id, 10)},
		})
		if err != nil {
			return err
		}
		if data.Code != 100 || data.Authority == "" {
			return fmt.Errorf("%w: %d %s", errGatewayRefused, data.Code, data.Message)
		}
		payment.Reference, payment.Url = data.Authority, zarinpalAPI+"/StartPay/"+url.PathEscape(data.Authority)
	case model.ShopPayCrypto:
		var answer struct {
			PaymentID  json.Number `json:"payment_id"`
			PayAddress string      `json:"pay_address"`
			PayAmount  json.Number `json:"pay_amount"`
			Currency   string      `json:"pay_currency"`
			ExtraID    string      `json:"payin_extra_id"`
			Message    string      `json:"message"`
		}
		// Rounded up to the cent, so the shop is never paid less than the price.
		cents := (payment.Amount*100 + bot.UsdRate - 1) / bot.UsdRate
		err := callGateway(ctx, http.MethodPost, cryptoAPI+"/payment", map[string]string{"x-api-key": bot.NowpaymentsKey}, map[string]any{
			"price_amount": json.Number(fmt.Sprintf("%d.%02d", cents/100, cents%100)), "price_currency": "usd", "pay_currency": bot.CryptoCurrency,
			"order_id": strconv.FormatInt(payment.Id, 10), "order_description": description,
		}, &answer)
		if err != nil {
			return err
		}
		if answer.PaymentID == "" || answer.PayAddress == "" {
			return fmt.Errorf("%w: %s", errGatewayRefused, answer.Message)
		}
		payment.Reference = answer.PaymentID.String()
		payment.Url = answer.PayAddress
		payment.Details = answer.PayAmount.String() + " " + answer.Currency
		if answer.ExtraID != "" {
			payment.Details += "\nmemo: " + answer.ExtraID
		}
	default:
		return nil
	}
	return database.GetDB().Model(payment).Select("reference", "url", "details").Updates(payment).Error
}

type gatewayState int

const (
	gatewayWaiting gatewayState = iota
	gatewayPaid
	gatewayClosed
)

// askGateway reads the result of a payment. Only the gateway's own answer confirms one.
func askGateway(ctx context.Context, bot *model.ShopBot, payment *model.ShopPayment) (gatewayState, error) {
	switch payment.Method {
	case model.ShopPayZarinpal:
		data, err := zarinpalCall(ctx, "verify", map[string]any{"merchant_id": bot.ZarinpalKey, "amount": payment.Amount, "authority": payment.Reference})
		if err != nil {
			return gatewayWaiting, err
		}
		// 101 is a payment that an earlier call, whose answer was lost, already verified.
		if data.Code == 100 || data.Code == 101 {
			return gatewayPaid, nil
		}
		if time.Since(time.UnixMilli(payment.CreatedAt)) > zarinpalLifetime {
			return gatewayClosed, nil
		}
	case model.ShopPayCrypto:
		var answer struct {
			Status    string      `json:"payment_status"`
			PaymentID json.Number `json:"payment_id"`
			OrderID   string      `json:"order_id"`
		}
		if err := callGateway(ctx, http.MethodGet, cryptoAPI+"/payment/"+url.PathEscape(payment.Reference), map[string]string{"x-api-key": bot.NowpaymentsKey}, nil, &answer); err != nil {
			return gatewayWaiting, err
		}
		if answer.OrderID != strconv.FormatInt(payment.Id, 10) {
			return gatewayWaiting, errGatewayRefused
		}
		switch answer.Status {
		case "finished":
			return gatewayPaid, nil
		case "failed", "expired", "refunded":
			return gatewayClosed, nil
		}
	}
	return gatewayWaiting, nil
}
