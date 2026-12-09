package catalog

import (
	"math"
	"testing"
)

// Unit test Tahap 0 (strangler pattern #3): helper normalisasi murni, tanpa
// DATABASE_URL sehingga selalu ikut berjalan di CI.

func TestNormalizeName(t *testing.T) {
	cases := map[string]string{
		"  Kopi   Sachet\tSusu  ": "Kopi Sachet Susu",
		"Gula\nPasir ":            "Gula Pasir",
		"":                        "",
		"   ":                     "",
		"Susu\u00a0UHT":           "Susu UHT",
	}
	for in, want := range cases {
		if got := normalizeName(in); got != want {
			t.Fatalf("normalizeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProductNameKey(t *testing.T) {
	a := productNameKey("KOPI SACHET SUSU")
	b := productNameKey("  kopi   sachet susu ")
	if a != b {
		t.Fatalf("productNameKey harus menyamakan kapitalisasi/spasi: %q vs %q", a, b)
	}
	if a != "KOPI SACHET SUSU" {
		t.Fatalf("unexpected key %q", a)
	}
	if productNameKey("Kopi Sachet Susu") == productNameKey("Kopi Sachet Susu 2") {
		t.Fatal("productNameKey tidak boleh menyamakan nama berbeda")
	}
}

func TestNormalizeBarcode(t *testing.T) {
	cases := map[string]string{
		" 899-1234 56 ":  "899123456",
		"\t899 123\n456": "899123456",
		"":               "",
		"   ":            "",
	}
	for in, want := range cases {
		if got := normalizeBarcode(in); got != want {
			t.Fatalf("normalizeBarcode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRoundCost4(t *testing.T) {
	if got := roundCost4(10000.0 / 300.0); got != 33.3333 {
		t.Fatalf("roundCost4(10000/300) = %v, want 33.3333", got)
	}
	if got := roundCost4(300); got != 300 {
		t.Fatalf("roundCost4(300) = %v, want 300", got)
	}
	// Loss 20 x 33,3333 = 667 (dibulatkan), bukan 660 seperti bila HPP dipaksa rupiah bulat 33.
	if got := int64(math.Round(20 * roundCost4(10000.0/300.0))); got != 667 {
		t.Fatalf("loss 20 x roundCost4(10000/300) = %d, want 667", got)
	}
}

func TestParseFlexibleDate(t *testing.T) {
	valid := map[string]string{
		"2027-03-01":           "2027-03-01",
		" 01/03/2027 ":         "2027-03-01",
		"01-03-2027":           "2027-03-01",
		"2027/03/01":           "2027-03-01",
		"2027-03-01T00:00:00Z": "2027-03-01",
	}
	for in, want := range valid {
		d, err := parseFlexibleDate(in)
		if err != nil {
			t.Fatalf("parseFlexibleDate(%q) error: %v", in, err)
		}
		if !d.Valid || d.Time.Format("2006-01-02") != want {
			t.Fatalf("parseFlexibleDate(%q) = %v (valid=%v), want %s", in, d.Time, d.Valid, want)
		}
	}

	empty, err := parseFlexibleDate("   ")
	if err != nil || empty.Valid {
		t.Fatalf("string kosong harus jadi tanggal tidak valid tanpa error, got valid=%v err=%v", empty.Valid, err)
	}

	for _, bad := range []string{"2027-13-40", "31/02/2027", "besok"} {
		if _, err := parseFlexibleDate(bad); err == nil {
			t.Fatalf("parseFlexibleDate(%q) seharusnya error", bad)
		}
	}
}

func TestParseStrangleMode(t *testing.T) {
	cases := map[string]strangleMode{
		"":          strangleOff,
		"off":       strangleOff,
		" SHADOW  ": strangleShadow,
		"Enforce":   strangleEnforce,
		"ngawur":    strangleOff,
	}
	for in, want := range cases {
		if got := parseStrangleMode(in); got != want {
			t.Fatalf("parseStrangleMode(%q) = %q, want %q", in, got, want)
		}
	}
}
