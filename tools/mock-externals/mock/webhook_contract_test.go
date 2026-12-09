package mock

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pavelgr1408/food-platform/pkg/webhook"
)

type callbackTransport func(*http.Request) (*http.Response, error)

func (f callbackTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func callbackRecorder(t *testing.T, path string, key []byte, bodies *[]map[string]any) *http.Client {
	t.Helper()
	return &http.Client{Transport: callbackTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.Path != path {
			t.Fatalf("callback HTTP request = %s %s", req.Method, req.URL.Path)
		}
		defer req.Body.Close()
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		if err := webhook.Verify(key, body, req.Header.Get(webhook.Header), time.Now(), 0); err != nil {
			t.Fatalf("verify callback: %v", err)
		}
		var payload map[string]any
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		if err := decoder.Decode(&payload); err != nil {
			t.Fatal(err)
		}
		*bodies = append(*bodies, payload)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
}

func TestWebhookContractPOS(t *testing.T) {
	const path = "/webhooks/payments/pos"
	var bodies []map[string]any
	key := []byte("pos-test-fixture")
	m := paymentMock{pos: true, ctx: context.Background(), hook: "http://payment.test" + path,
		secret: key, client: callbackRecorder(t, path, key, &bodies)}
	op := gwOp{ID: "receipt-ref", OrderID: uuid.NewString(), Reference: uuid.NewString(), Status: "paid",
		Amount: 54990, Currency: "RUB", Fiscal: gwFiscal{"receiptId": "test-receipt"}}
	eventID := uuid.NewString()
	m.deliver(&op, eventID)
	m.deliver(&op, eventID)
	if len(bodies) != 2 {
		t.Fatalf("callbacks = %d, want 2", len(bodies))
	}
	for _, body := range bodies {
		if body["eventId"] != eventID || body["orderId"] != op.OrderID || body["paymentId"] != op.Reference ||
			body["status"] != "paid" || body["externalRef"] != op.ID {
			t.Fatalf("invalid POS callback: %v", body)
		}
		amount, ok := body["amount"].(map[string]any)
		if !ok || amount["amount"] != json.Number(strconv.FormatInt(op.Amount, 10)) ||
			amount["currency"] != op.Currency || body["fiscalData"] == nil {
			t.Fatalf("invalid POS amount or fiscal data: %v", body)
		}
	}
}

func TestWebhookContractCourier(t *testing.T) {
	const path = "/webhooks/delivery/status"
	var bodies []map[string]any
	key := []byte("courier-test-fixture")
	m := courierMock{ctx: context.Background(), hook: "http://delivery.test" + path,
		secret: key, client: callbackRecorder(t, path, key, &bodies)}
	job := cJob{ID: "external-delivery", Key: uuid.NewString(), OrderID: uuid.NewString(), Status: "en_route",
		CourierID: "courier-fixture", Name: "Курьер", Paid: true}
	eventID := uuid.NewString()
	event := cHook{JobID: job.ID, EventID: eventID, Status: job.Status}
	body := m.hookBody(&job, eventID)
	m.deliver(event, body)
	m.deliver(event, body)
	if len(bodies) != 2 {
		t.Fatalf("callbacks = %d, want 2", len(bodies))
	}
	for _, body := range bodies {
		if body["eventId"] != eventID || body["orderId"] != job.OrderID || body["deliveryId"] != job.Key ||
			body["status"] != "en_route" || body["paid"] != true || body["courier"] == nil {
			t.Fatalf("invalid courier callback: %v", body)
		}
		stamp, _ := body["timestamp"].(string)
		if _, err := time.Parse(time.RFC3339Nano, stamp); err != nil {
			t.Fatalf("invalid callback timestamp: %v", err)
		}
	}
}
