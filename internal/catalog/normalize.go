package catalog

import (
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// Strangler pattern (#3): kumpulan helper murni untuk normalisasi & validasi
// input katalog. Helper dipanggil dari jalur produksi (CreateProduct,
// UpdateProduct, StockIn) melalui productFindings / stockInFindings di
// service.go dengan tiga tingkatan rollout (CATALOG_STRANGLE_MODE):
//   - off     : perilaku lama, tanpa pemeriksaan apa pun (default).
//   - shadow  : temuan dicatat sebagai warning, data sama sekali tidak diubah.
//   - enforce : temuan dicatat sebagai warning DAN payload dirapikan ke bentuk
//     kanonik kolom basis data (nama, SKU/barcode, HPP 4 desimal, tanggal EXP
//     longgar iPOS). Kontrak JSON view tidak bertambah field.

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

// --- Tahap 2 (#3): penerapan normalisasi pada mode enforce ---

// active melaporkan apakah mode memeriksa drift normalisasi (shadow & enforce).
func (m strangleMode) active() bool {
	return m == strangleShadow || m == strangleEnforce
}

// enforcing melaporkan apakah mode merapikan payload dan menolak data yang
// tidak bisa dirapikan secara deterministik (mis. satuan jual tak dikenal
// pada stok masuk).
func (m strangleMode) enforcing() bool {
	return m == strangleEnforce
}

// normalizeUnitName menghasilkan kunci pembanding nama satuan yang setara
// dengan bentuk simpanan validateUnits (huruf besar, spasi tunggal).
func normalizeUnitName(s string) string {
	return strings.ToUpper(normalizeName(s))
}

// parseExpiryForMode memilih parser tanggal kedaluwarsa menurut mode. Mode
// enforce menerima format longgar hasil ekspor iPOS (DD/MM/YYYY); mode off &
// shadow tetap memakai parser ISO lama supaya perilaku produksi tidak berubah
// sebelum flag dinaikkan bertahap.
func parseExpiryForMode(raw string, mode strangleMode) (pgtype.Date, error) {
	if mode.enforcing() {
		return parseFlexibleDate(raw)
	}
	return parseNullableDate(raw)
}

// normalizeSaveProductInput menyalin payload produk ke bentuk kanonik basis
// data (nama/alias tanpa whitespace ganda, SKU & barcode tanpa
// spasi/tanda hubung, HPP 4 desimal non-negatif) tanpa menyentuh nilai milik
// pemanggil. Hanya dipakai pada mode enforce; mode off & shadow tidak
// memanggil helper ini sama sekali.
func normalizeSaveProductInput(in SaveProductInput) SaveProductInput {
	out := in
	out.Name = normalizeName(in.Name)
	out.Alias = normalizeName(in.Alias)
	out.SKU = strings.ToUpper(normalizeBarcode(in.SKU))
	out.Rack = strings.ToUpper(normalizeName(in.Rack))
	if out.CostPrice < 0 {
		out.CostPrice = 0
	}
	out.CostPrice = roundCost4(out.CostPrice)
	out.Units = normalizeUnits(in.Units)
	out.Batches = normalizeBatches(in.Batches)
	return out
}

// normalizeUnits merapikan nama satuan & barcode satuan agar cocok dengan
// index unik barcode per tenant. Barcode yang menjadi kosong setelah
// normalisasi dibuat NULL.
func normalizeUnits(units []UnitPayload) []UnitPayload {
	if len(units) == 0 {
		return units
	}
	out := make([]UnitPayload, len(units))
	for i, u := range units {
		u.Unit = normalizeUnitName(u.Unit)
		if u.Barcode != nil {
			if code := normalizeBarcode(*u.Barcode); code != "" {
				u.Barcode = &code
			} else {
				u.Barcode = nil
			}
		}
		out[i] = u
	}
	return out
}

// normalizeBatches merapikan kode batch (whitespace) dan HPP batch ke 4
// desimal sesuai kolom NUMERIC(14,4); HPP <= 0 tetap dibiarkan agar jalur
// fallback defaultCost di replaceBatches tetap berjalan.
func normalizeBatches(batches []BatchInput) []BatchInput {
	if len(batches) == 0 {
		return batches
	}
	out := make([]BatchInput, len(batches))
	for i, b := range batches {
		b.Code = normalizeName(b.Code)
		if b.UnitCost > 0 {
			b.UnitCost = roundCost4(b.UnitCost)
		}
		out[i] = b
	}
	return out
}
