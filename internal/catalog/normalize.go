package catalog

import (
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// Tahap 1 strangler pattern (#3): kumpulan helper murni untuk normalisasi &
// validasi input katalog. Mulai Tahap 1, helper dipanggil dari jalur produksi
// (CreateProduct, UpdateProduct, StockIn) melalui productFindings /
// stockInFindings di service.go, tetapi hanya dalam mode shadow
// (CATALOG_STRANGLE_MODE=shadow): temuan dicatat sebagai warning tanpa
// memblokir atau mengubah data yang masuk. Mode enforce diaktifkan di Tahap 2.

// strangleMode mengatur sejauh mana normalisasi input katalog diberlakukan.
type strangleMode string

const (
	// strangleOff: perilaku lama, tanpa validasi/normalisasi baru (default).
	strangleOff strangleMode = "off"
	// strangleShadow: baris bermasalah hanya dicatat sebagai warning.
	strangleShadow strangleMode = "shadow"
	// strangleEnforce: baris bermasalah ditolak.
	strangleEnforce strangleMode = "enforce"
)

// strangleModeEnvKey adalah nama env var feature flag rollout katalog.
const strangleModeEnvKey = "CATALOG_STRANGLE_MODE"

// parseStrangleMode memetakan nilai env ke mode. Nilai tak dikenal jatuh ke
// strangleOff supaya kesalahan konfigurasi tidak pernah mengubah perilaku.
func parseStrangleMode(raw string) strangleMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "shadow":
		return strangleShadow
	case "enforce":
		return strangleEnforce
	default:
		return strangleOff
	}
}

// catalogStrangleMode membaca flag rollout dari environment.
func catalogStrangleMode() strangleMode {
	return parseStrangleMode(os.Getenv(strangleModeEnvKey))
}

// normalizeName merapikan nama item: semua run whitespace (spasi ganda, tab,
// newline, non-breaking space) diringkas menjadi satu spasi dan di-trim.
// Kapitalisasi dipertahankan agar nama tampilan tetap seperti yang diketik kasir.
func normalizeName(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// productNameKey menghasilkan kunci pembanding nama item untuk deteksi duplikat
// (mis. "KOPI SACHET SUSU" vs "Kopi  Sachet Susu" dianggap sama).
func productNameKey(s string) string {
	return strings.ToUpper(normalizeName(s))
}

// normalizeBarcode membuang spasi dan tanda hubung dari barcode hasil impor
// iPOS agar cocok dengan index unik idx_product_units_tenant_barcode.
func normalizeBarcode(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\n', '\r', '\u00a0', '-':
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

// roundCost4 membulatkan HPP ke 4 desimal, sesuai kolom NUMERIC(14,4) pada
// products.cost_price dan product_batches.unit_cost. Berbeda dengan
// roundQty3 (kuantitas) dan dengan pembulatan rupiah bulat untuk harga jual.
func roundCost4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

// flexibleDateLayouts adalah format tanggal yang diterima dari hasil ekspor iPOS.
// Format non-ISO dianggap DD/MM/YYYY (konvensi Indonesia), bukan MM/DD/YYYY.
var flexibleDateLayouts = []string{
	"2006-01-02",
	time.RFC3339,
	"02/01/2006",
	"02-01-2006",
	"2006/01/02",
}

// parseFlexibleDate mem-parse tanggal kedaluwarsa dari format yang lebih longgar
// daripada parseNullableDate (khusus YYYY-MM-DD). String kosong berarti tanpa
// tanggal. Error selalu menyebut nama field agar laporan impor bisa ditindaklanjuti.
func parseFlexibleDate(s string) (pgtype.Date, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return pgtype.Date{Valid: false}, nil
	}
	for _, layout := range flexibleDateLayouts {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return pgtype.Date{Time: t, Valid: true}, nil
		}
	}
	return pgtype.Date{}, fmt.Errorf("expiry_date tidak dikenali: %q (contoh valid: 2027-03-01 atau 01/03/2027)", trimmed)
}
