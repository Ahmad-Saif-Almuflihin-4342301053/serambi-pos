package qris

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// TLV represents one parsed EMVCo Tag-Length-Value segment.
type TLV struct {
	Tag    string
	Length int
	Value  string
}

// Meta holds human-readable merchant metadata parsed from a QRIS payload.
type Meta struct {
	MerchantName string `json:"merchant_name"`
	MerchantCity string `json:"merchant_city"`
	NMID         string `json:"nmid"`
	Terminal     string `json:"terminal"`
	IsDynamic    bool   `json:"is_dynamic"`
	Amount       int64  `json:"amount,omitempty"`
}

// CRC16CCITT computes the 4-char uppercase CRC16-CCITT-FALSE checksum over UTF-8 bytes (poly 0x1021, init 0xFFFF).
func CRC16CCITT(payload string) string {
	crc := uint16(0xFFFF)
	for i := 0; i < len(payload); i++ {
		crc ^= uint16(payload[i]) << 8
		for bit := 0; bit < 8; bit++ {
			if (crc & 0x8000) != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return fmt.Sprintf("%04X", crc)
}

// ParseTLV decodes an EMVCo TLV string into ordered segments.
func ParseTLV(payload string) ([]TLV, error) {
	src := strings.TrimSpace(payload)
	if len(src) < 12 {
		return nil, errors.New("payload QRIS terlalu pendek atau tidak valid")
	}
	var tags []TLV
	for idx := 0; idx < len(src); {
		if idx+4 > len(src) {
			return nil, fmt.Errorf("struktur TLV QRIS terpotong pada posisi %d", idx)
		}
		tag := src[idx : idx+2]
		lenStr := src[idx+2 : idx+4]
		length, err := strconv.Atoi(lenStr)
		if err != nil || length < 0 {
			return nil, fmt.Errorf("panjang TLV tidak valid pada tag %s", tag)
		}
		start := idx + 4
		end := start + length
		if end > len(src) {
			return nil, fmt.Errorf("nilai tag %s melebihi panjang payload", tag)
		}
		tags = append(tags, TLV{Tag: tag, Length: length, Value: src[start:end]})
		idx = end
	}
	return tags, nil
}

// ValidatePayload verifies EMVCo tag 00=01 and trailing CRC16 checksum tag 63.
func ValidatePayload(payload string) ([]TLV, error) {
	clean := strings.TrimSpace(payload)
	tags, err := ParseTLV(clean)
	if err != nil {
		return nil, err
	}
	hasTag00 := false
	for _, t := range tags {
		if t.Tag == "00" && t.Value == "01" {
			hasTag00 = true
			break
		}
	}
	if !hasTag00 {
		return nil, errors.New("tag 00 harus bernilai 01 (EMVCo)")
	}
	last := tags[len(tags)-1]
	if last.Tag != "63" || last.Length != 4 {
		return nil, errors.New("tag 63 (CRC16) tidak ditemukan di akhir payload")
	}
	expected := CRC16CCITT(clean[:len(clean)-4])
	if !strings.EqualFold(expected, last.Value) {
		return nil, fmt.Errorf("checksum CRC16 tidak cocok (terbaca %s, seharusnya %s)", last.Value, expected)
	}
	return tags, nil
}

// GenerateDynamicQRIS converts a static EMVCo QRIS payload into a dynamic payload locked to `amount`.
func GenerateDynamicQRIS(staticPayload string, amount int64) (string, error) {
	if amount <= 0 {
		return "", errors.New("nominal QRIS harus lebih besar dari 0")
	}
	tags, err := ValidatePayload(staticPayload)
	if err != nil {
		return "", err
	}
	amountStr := strconv.FormatInt(amount, 10)
	if len(amountStr) > 13 {
		return "", errors.New("nominal QRIS melebihi batas digit EMVCo")
	}
	tag54 := TLV{Tag: "54", Length: len(amountStr), Value: amountStr}

	var rebuilt []TLV
	hasTag01 := false
	insertedAmount := false

	for _, t := range tags {
		if t.Tag == "63" || t.Tag == "54" {
			continue
		}
		if t.Tag == "01" {
			hasTag01 = true
			rebuilt = append(rebuilt, TLV{Tag: "01", Length: 2, Value: "12"})
			continue
		}
		if (t.Tag == "58" || t.Tag == "59") && !insertedAmount {
			rebuilt = append(rebuilt, tag54)
			insertedAmount = true
		}
		rebuilt = append(rebuilt, t)
	}

	if !hasTag01 {
		if len(rebuilt) >= 1 {
			rebuilt = append(rebuilt[:1], append([]TLV{{Tag: "01", Length: 2, Value: "12"}}, rebuilt[1:]...)...)
		} else {
			rebuilt = append(rebuilt, TLV{Tag: "01", Length: 2, Value: "12"})
		}
	}
	if !insertedAmount {
		rebuilt = append(rebuilt, tag54)
	}

	var body strings.Builder
	for _, t := range rebuilt {
		fmt.Fprintf(&body, "%s%02d%s", t.Tag, len(t.Value), t.Value)
	}
	body.WriteString("6304")
	return body.String() + CRC16CCITT(body.String()), nil
}

// ExtractMeta parses merchant details from an EMVCo QRIS payload.
func ExtractMeta(payload string) Meta {
	meta := Meta{MerchantName: "MERCHANT QRIS"}
	tags, err := ParseTLV(payload)
	if err != nil {
		return meta
	}
	for _, t := range tags {
		switch t.Tag {
		case "01":
			meta.IsDynamic = t.Value == "12"
		case "54":
			if amt, err := strconv.ParseInt(t.Value, 10, 64); err == nil {
				meta.Amount = amt
			}
		case "59":
			if t.Value != "" {
				meta.MerchantName = t.Value
			}
		case "60":
			meta.MerchantCity = t.Value
		case "51":
			if sub, err := ParseTLV(t.Value); err == nil {
				for _, s := range sub {
					if s.Tag == "02" {
						meta.NMID = s.Value
					}
				}
			}
		case "62":
			if sub, err := ParseTLV(t.Value); err == nil {
				for _, s := range sub {
					if s.Tag == "07" {
						meta.Terminal = s.Value
					}
				}
			}
		}
	}
	return meta
}

// BuildFallbackStaticQRIS constructs a valid demo/fallback static EMVCo QRIS payload for a store name.
func BuildFallbackStaticQRIS(storeName string) string {
	name := strings.TrimSpace(storeName)
	if name == "" {
		name = "TOKO SERAMBI BERKAH"
	}
	if len(name) > 25 {
		name = name[:25]
	}
	tlv := func(tag, val string) string {
		return fmt.Sprintf("%s%02d%s", tag, len(val), val)
	}
	tag51 := tlv("00", "ID.CO.BRI.WWW") + tlv("02", "ID1020000000001") + tlv("03", "UMI")
	body := tlv("00", "01") +
		tlv("01", "11") +
		tlv("51", tag51) +
		tlv("52", "5411") +
		tlv("53", "360") +
		tlv("58", "ID") +
		tlv("59", strings.ToUpper(name)) +
		tlv("60", "JAKARTA") +
		tlv("61", "12345") +
		"6304"
	return body + CRC16CCITT(body)
}
