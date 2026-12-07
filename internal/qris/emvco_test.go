package qris_test

import (
	"testing"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/qris"
)

func TestCRC16CCITTOfficialVector(t *testing.T) {
	if got := qris.CRC16CCITT("123456789"); got != "29B1" {
		t.Fatalf("expected 29B1, got %s", got)
	}
}

func TestStaticToDynamicQRIS(t *testing.T) {
	staticPayload := qris.BuildFallbackStaticQRIS("TOKO SERAMBI BERKAH")
	if _, err := qris.ValidatePayload(staticPayload); err != nil {
		t.Fatalf("fallback static QRIS invalid: %v", err)
	}

	dyn, err := qris.GenerateDynamicQRIS(staticPayload, 178500)
	if err != nil {
		t.Fatalf("GenerateDynamicQRIS failed: %v", err)
	}
	if _, err := qris.ValidatePayload(dyn); err != nil {
		t.Fatalf("dynamic QRIS CRC invalid: %v", err)
	}

	meta := qris.ExtractMeta(dyn)
	if !meta.IsDynamic || meta.Amount != 178500 || meta.MerchantName != "TOKO SERAMBI BERKAH" || meta.NMID != "ID1020000000001" {
		t.Fatalf("unexpected dynamic QRIS meta: %+v", meta)
	}
}

func TestRejectInvalidQRISAndZeroAmount(t *testing.T) {
	staticPayload := qris.BuildFallbackStaticQRIS("TOKO TEST")
	if _, err := qris.GenerateDynamicQRIS(staticPayload, 0); err == nil {
		t.Fatalf("expected error for zero amount")
	}
	if _, err := qris.GenerateDynamicQRIS(staticPayload, -500); err == nil {
		t.Fatalf("expected error for negative amount")
	}
	corrupted := staticPayload[:len(staticPayload)-4] + "0000"
	if _, err := qris.ValidatePayload(corrupted); err == nil {
		t.Fatalf("expected error for corrupted CRC")
	}
}
