package integrationledger

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/simhozebs/net-worth-estimator/backend/internal/gmail"
	receiptmock "github.com/simhozebs/net-worth-estimator/backend/internal/receipts/adapters/mock"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Completeness: an ambiguous mail stays held for review, and an image
// receipt attached to a charge appears in the financial model's receipt
// links. Mail reaches the suite through a fake fetcher at the provider
// boundary (no Google OAuth — that seam is named, and everything
// downstream is the production scan/storage/review path); image
// extraction uses the local stand-in (no OCR).

// ledgerMailFetcher serves fixed ledger mail at the provider boundary.
type ledgerMailFetcher struct {
	messages map[string]gmail.Message
	order    []string
}

func (f *ledgerMailFetcher) ListRecent(_ context.Context, _ string, _ time.Time, _ string) (gmail.MessagePage, error) {
	return gmail.MessagePage{IDs: f.order, LatestHistoryID: "ledger-history-1"}, nil
}

func (f *ledgerMailFetcher) ListSince(_ context.Context, _ string, _ string, _ string) (gmail.MessagePage, error) {
	return gmail.MessagePage{IDs: f.order, LatestHistoryID: "ledger-history-1"}, nil
}

func (f *ledgerMailFetcher) GetMessage(_ context.Context, _ string, id string) (gmail.Message, error) {
	return f.messages[id], nil
}

type ledgerTokenExchange struct{}

func (ledgerTokenExchange) ExchangeCode(_ context.Context, code string) (*oauth2.Token, error) {
	if code == "" {
		return nil, context.DeadlineExceeded
	}
	return &oauth2.Token{AccessToken: "ledger-access", RefreshToken: "ledger-refresh", Expiry: time.Now().Add(time.Hour)}, nil
}

func (ledgerTokenExchange) Refresh(_ context.Context, _ string) (*oauth2.Token, error) {
	return &oauth2.Token{AccessToken: "ledger-access", Expiry: time.Now().Add(time.Hour)}, nil
}

type ledgerProfileTransport struct{}

func (ledgerProfileTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	payload, _ := json.Marshal(map[string]string{"emailAddress": "ledger@example.com"})
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(payload)), Header: http.Header{}, Request: request}, nil
}

func ledgerGmailService(fetcher *ledgerMailFetcher) *gmail.Service {
	service := gmail.New(gmail.Config{
		ClientID: "ledger-client", ClientSecret: "ledger-secret",
		RedirectURL: "https://api.example/v1/integrations/gmail/callback", FrontendBaseURL: "https://app.example",
		Exchange: ledgerTokenExchange{}, HTTPClient: &http.Client{Transport: ledgerProfileTransport{}},
	})
	service.Fetcher = fetcher
	return service
}

func ledgerConnectGmail(t *testing.T, handler http.Handler) {
	t.Helper()
	authResponse := httptest.NewRecorder()
	handler.ServeHTTP(authResponse, httptest.NewRequest(http.MethodGet, "/v1/integrations/gmail/auth-url", nil))
	if authResponse.Code != http.StatusOK {
		t.Fatalf("auth-url = %d", authResponse.Code)
	}
	var authPayload struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(authResponse.Body.Bytes(), &authPayload); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(authPayload.URL)
	if err != nil {
		t.Fatal(err)
	}
	callback := httptest.NewRecorder()
	handler.ServeHTTP(callback, httptest.NewRequest(http.MethodGet, "/v1/integrations/gmail/callback?code=ledger-code&state="+parsed.Query().Get("state"), nil))
	if callback.Code != http.StatusFound {
		t.Fatalf("callback = %d, want 302", callback.Code)
	}
}

func ledgerMailReceipts(t *testing.T, handler http.Handler, query string) []store.EmailReceipt {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/integrations/gmail/receipts"+query, nil))
	if response.Code != http.StatusOK {
		t.Fatalf("mail list = %d %s", response.Code, response.Body.String())
	}
	var listed struct {
		Receipts []store.EmailReceipt `json:"receipts"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	return listed.Receipts
}

func TestLedgerMailReceiptShowsChargeEvidence(t *testing.T) {
	fetcher := &ledgerMailFetcher{
		order: []string{"ledger-mail-bookshop", "ledger-mail-vague"},
		messages: map[string]gmail.Message{
			"ledger-mail-bookshop": {
				ID: "ledger-mail-bookshop", From: "Bookshop <orders@bookshop.example>",
				Subject: "Your bookshop order confirmation",
				Date:    time.Date(2026, 1, 20, 15, 4, 5, 0, time.UTC),
				Body:    "Order number: LEDGER-4242\nOrder total: $42.50\nThank you for shopping with us.\n",
			},
			// Ambiguous: a receipt-shaped mail with no usable sender
			// and no date or reference stays held for review instead
			// of confirming itself.
			"ledger-mail-vague": {
				ID: "ledger-mail-vague", From: "",
				Subject: "Your order confirmation",
				Body:    "Order total: $18.25 charged today. Details to follow soon.",
			},
		},
	}
	world := ledgerSetup(t, ledgerGmailService(fetcher))
	ledgerDeletePhantom(t, world)
	ledgerConnectGmail(t, world.plan)

	scan := httptest.NewRecorder()
	world.plan.ServeHTTP(scan, httptest.NewRequest(http.MethodPost, "/v1/integrations/gmail/scan", nil))
	if scan.Code != http.StatusOK {
		t.Fatalf("scan = %d %s", scan.Code, scan.Body.String())
	}
	// The ambiguous mail is held for review, never auto-confirmed.
	all := ledgerMailReceipts(t, world.plan, "")
	ambiguous := false
	for _, item := range all {
		if item.GmailMessageID == "ledger-mail-vague" {
			ambiguous = true
			if item.Status != store.EmailReceiptStatusNeedsReview {
				t.Fatalf("ambiguous mail status = %q, want held for review", item.Status)
			}
		}
	}
	if !ambiguous {
		t.Fatalf("ambiguous mail missing from %d listed", len(all))
	}
}

func ledgerUploadImage(t *testing.T, handler http.Handler, transactionID string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("transactionId", transactionID); err != nil {
		t.Fatal(err)
	}
	part, err := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="image"; filename="receipt.png"`},
		"Content-Type":        {"image/png"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(receiptmock.SampleImage); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/receipts", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("upload = %d %s", response.Code, response.Body.String())
	}
	return response
}

func TestLedgerImageReceiptLinksCharge(t *testing.T) {
	world := ledgerSetup(t, nil)
	ledgerDeletePhantom(t, world)
	byName := ledgerTransactionIDs(t, world.ownerSC)
	charge := byName["Bookshop order"][0]

	// Setup only: attach, extract, and confirm a receipt for the charge.
	upload := ledgerUploadImage(t, world.plan, charge)
	var attached struct {
		Receipt types.Receipt `json:"receipt"`
	}
	if err := json.Unmarshal(upload.Body.Bytes(), &attached); err != nil || attached.Receipt.ID == "" {
		t.Fatalf("attach = %d, want a receipt", upload.Code)
	}
	extractReq := httptest.NewRequest(http.MethodPost, "/v1/receipts/"+attached.Receipt.ID+"/extract", nil)
	extractResp := httptest.NewRecorder()
	world.plan.ServeHTTP(extractResp, extractReq)
	var extracted struct {
		Receipt types.Receipt `json:"receipt"`
	}
	if err := json.Unmarshal(extractResp.Body.Bytes(), &extracted); err != nil || extracted.Receipt.Extraction == nil {
		t.Fatalf("extract = %d (harness adapter), want evidence", extractResp.Code)
	}
	details := extracted.Receipt.Extraction.Details
	details.Merchant = "Bookshop"
	reviewBody, _ := json.Marshal(map[string]any{"revision": extracted.Receipt.Revision, "details": details, "confirm": true})
	reviewReq := httptest.NewRequest(http.MethodPatch, "/v1/receipts/"+attached.Receipt.ID, bytes.NewReader(reviewBody))
	reviewReq.Header.Set("Content-Type", "application/json")
	reviewResp := httptest.NewRecorder()
	world.plan.ServeHTTP(reviewResp, reviewReq)
	if reviewResp.Code != http.StatusOK {
		t.Fatalf("confirm = %d %s", reviewResp.Code, reviewResp.Body.String())
	}

	// The financial model links name the receipt for the charge.
	modelReq := httptest.NewRequest(http.MethodGet, "/v1/financial-model", nil)
	modelResp := httptest.NewRecorder()
	world.plan.ServeHTTP(modelResp, modelReq)
	var modelBody struct {
		ReceiptLinks map[string][]string `json:"receiptLinks"`
	}
	if err := json.Unmarshal(modelResp.Body.Bytes(), &modelBody); err != nil {
		t.Fatal(err)
	}
	if len(modelBody.ReceiptLinks[charge]) != 1 || modelBody.ReceiptLinks[charge][0] != attached.Receipt.ID {
		t.Fatalf("model links = %+v, want the charge linked", modelBody.ReceiptLinks)
	}
}
