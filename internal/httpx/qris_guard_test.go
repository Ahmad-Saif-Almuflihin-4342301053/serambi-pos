package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/orders"
)

func TestWriteOrderErrorQrisNotConfigured(t *testing.T) {
	rec := httptest.NewRecorder()
	writeOrderError(rec, "qris_error", orders.ErrQrisNotConfigured)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected HTTP 422, got %d", rec.Code)
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error JSON: %v", err)
	}
	if payload["error"] != "qris_not_configured" {
		t.Fatalf("expected error qris_not_configured, got %q", payload["error"])
	}
}
