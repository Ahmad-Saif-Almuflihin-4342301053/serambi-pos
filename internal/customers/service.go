package customers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/db"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrCustomerNotFound = errors.New("pelanggan tidak ditemukan")

// CustomerDTO matches the frontend customer object shape, including custom_prices keyed by "<product_id>:<unit>".
type CustomerDTO struct {
	ID             string           `json:"id"`
	Code           string           `json:"code"`
	Name           string           `json:"name"`
	Type           string           `json:"type"`
	DefaultTier    string           `json:"default_tier"`
	PriceMarkupPct int32            `json:"price_markup_pct"`
	PhoneWA        string           `json:"phone_wa"`
	IsDefault      bool             `json:"is_default"`
	CustomPrices   map[string]int64 `json:"custom_prices"`
}

// CreateCustomerInput represents a new customer creation payload.
type CreateCustomerInput struct {
	Name        string `json:"name"`
	PhoneWA     string `json:"phone_wa"`
	DefaultTier string `json:"default_tier"`
	Type        string `json:"type"`
}

// UpdateCustomerInput updates profile metadata, markup/discount %, and per-(product_id:unit) custom prices.
type UpdateCustomerInput struct {
	Name           string           `json:"name"`
	PhoneWA        string           `json:"phone_wa"`
	DefaultTier    string           `json:"default_tier"`
	Type           string           `json:"type"`
	PriceMarkupPct int32            `json:"price_markup_pct"`
	CustomPrices   map[string]int64 `json:"custom_prices"`
}

// Service manages tenant-isolated customers and customer-specific unit pricing.
type Service struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

// NewService creates a customers Service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{
		pool:    pool,
		queries: sqlc.New(pool),
	}
}

// ListCustomers returns all customers for tenantID (seeding default "Pembeli Umum" on first access) with custom_prices.
func (s *Service) ListCustomers(ctx context.Context, tenantID pgtype.UUID) ([]CustomerDTO, error) {
	rows, err := s.queries.ListCustomersByTenant(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list customers: %w", err)
	}
	if len(rows) == 0 {
		if _, err := s.queries.CreateCustomer(ctx, sqlc.CreateCustomerParams{
			TenantID:     tenantID,
			Code:         "UMUM",
			Name:         "Pembeli Umum",
			CustomerType: "RETAIL",
			DefaultTier:  "RETAIL",
			IsDefault:    true,
		}); err != nil {
			return nil, fmt.Errorf("seed default customer: %w", err)
		}
		rows, err = s.queries.ListCustomersByTenant(ctx, tenantID)
		if err != nil {
			return nil, fmt.Errorf("re-list customers: %w", err)
		}
	}

	prices, err := s.queries.ListCustomerPricesByTenant(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list customer prices: %w", err)
	}

	priceMapByCust := make(map[string]map[string]int64)
	for _, p := range prices {
		cid := p.CustomerID.String()
		if priceMapByCust[cid] == nil {
			priceMapByCust[cid] = make(map[string]int64)
		}
		key := p.ProductID.String() + ":" + p.UnitName
		priceMapByCust[cid][key] = p.CustomPrice
	}

	out := make([]CustomerDTO, 0, len(rows))
	for _, c := range rows {
		cid := c.ID.String()
		cp := priceMapByCust[cid]
		if cp == nil {
			cp = map[string]int64{}
		}
		out = append(out, CustomerDTO{
			ID:             cid,
			Code:           c.Code,
			Name:           c.Name,
			Type:           c.CustomerType,
			DefaultTier:    c.DefaultTier,
			PriceMarkupPct: c.PriceMarkupPct,
			PhoneWA:        c.PhoneWa,
			IsDefault:      c.IsDefault,
			CustomPrices:   cp,
		})
	}
	return out, nil
}

// CreateCustomer adds a new customer strictly under tenantID.
func (s *Service) CreateCustomer(ctx context.Context, tenantID pgtype.UUID, in CreateCustomerInput) (CustomerDTO, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return CustomerDTO{}, errors.New("nama pelanggan wajib diisi")
	}
	tier := normalizeTier(in.DefaultTier)
	cType := normalizeType(in.Type, tier)

	row, err := s.queries.CreateCustomer(ctx, sqlc.CreateCustomerParams{
		TenantID:     tenantID,
		Code:         generateCustomerCode(name),
		Name:         name,
		CustomerType: cType,
		DefaultTier:  tier,
		PhoneWa:      strings.TrimSpace(in.PhoneWA),
		IsDefault:    false,
	})
	if err != nil {
		return CustomerDTO{}, fmt.Errorf("create customer: %w", err)
	}
	return CustomerDTO{
		ID:             row.ID.String(),
		Code:           row.Code,
		Name:           row.Name,
		Type:           row.CustomerType,
		DefaultTier:    row.DefaultTier,
		PriceMarkupPct: row.PriceMarkupPct,
		PhoneWA:        row.PhoneWa,
		IsDefault:      row.IsDefault,
		CustomPrices:   map[string]int64{},
	}, nil
}

// UpdateCustomer updates customer details and atomically replaces custom_prices for tenantID.
func (s *Service) UpdateCustomer(ctx context.Context, tenantID, customerID pgtype.UUID, in UpdateCustomerInput) (CustomerDTO, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return CustomerDTO{}, errors.New("nama pelanggan wajib diisi")
	}

	tier := normalizeTier(in.DefaultTier)
	cType := normalizeType(in.Type, tier)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CustomerDTO{}, fmt.Errorf("begin update customer: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	row, err := q.UpdateCustomer(ctx, sqlc.UpdateCustomerParams{
		ID:             customerID,
		TenantID:       tenantID,
		Name:           name,
		CustomerType:   cType,
		DefaultTier:    tier,
		PriceMarkupPct: in.PriceMarkupPct,
		PhoneWa:        strings.TrimSpace(in.PhoneWA),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CustomerDTO{}, ErrCustomerNotFound
		}
		return CustomerDTO{}, fmt.Errorf("update customer: %w", err)
	}

	if err := q.DeleteCustomerPricesByCustomer(ctx, sqlc.DeleteCustomerPricesByCustomerParams{
		TenantID:   tenantID,
		CustomerID: customerID,
	}); err != nil {
		return CustomerDTO{}, fmt.Errorf("clear custom prices: %w", err)
	}

	resolvedPrices := make(map[string]int64)
	for rawKey, price := range in.CustomPrices {
		if price <= 0 {
			continue
		}
		parts := strings.SplitN(rawKey, ":", 2)
		if len(parts) != 2 {
			continue
		}
		prodID, err := db.ParseUUID(strings.TrimSpace(parts[0]))
		if err != nil {
			continue
		}
		unitName := strings.ToUpper(strings.TrimSpace(parts[1]))
		unitRow, err := q.GetProductUnitByProductAndName(ctx, sqlc.GetProductUnitByProductAndNameParams{
			TenantID:  tenantID,
			ProductID: prodID,
			UnitName:  unitName,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return CustomerDTO{}, fmt.Errorf("lookup product unit for custom price: %w", err)
		}
		if err := q.UpsertCustomerPrice(ctx, sqlc.UpsertCustomerPriceParams{
			TenantID:      tenantID,
			CustomerID:    customerID,
			ProductUnitID: unitRow.ID,
			CustomPrice:   price,
		}); err != nil {
			return CustomerDTO{}, fmt.Errorf("upsert custom price: %w", err)
		}
		resolvedPrices[prodID.String()+":"+unitName] = price
	}

	if err := tx.Commit(ctx); err != nil {
		return CustomerDTO{}, fmt.Errorf("commit update customer: %w", err)
	}

	return CustomerDTO{
		ID:             row.ID.String(),
		Code:           row.Code,
		Name:           row.Name,
		Type:           row.CustomerType,
		DefaultTier:    row.DefaultTier,
		PriceMarkupPct: row.PriceMarkupPct,
		PhoneWA:        row.PhoneWa,
		IsDefault:      row.IsDefault,
		CustomPrices:   resolvedPrices,
	}, nil
}

func normalizeTier(t string) string {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case "WHOLESALE", "CUSTOM", "MARKUP", "DISCOUNT":
		return strings.ToUpper(strings.TrimSpace(t))
	default:
		return "RETAIL"
	}
}

func normalizeType(t, tier string) string {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case "RETAIL", "WHOLESALE", "B2B":
		return strings.ToUpper(strings.TrimSpace(t))
	default:
		if tier == "WHOLESALE" || tier == "CUSTOM" {
			return "B2B"
		}
		return "RETAIL"
	}
}

func generateCustomerCode(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
		if b.Len() >= 8 {
			break
		}
	}
	prefix := b.String()
	if prefix == "" {
		prefix = "CUST"
	}
	suf := make([]byte, 2)
	_, _ = rand.Read(suf)
	return prefix + "-" + strings.ToUpper(hex.EncodeToString(suf))
}
