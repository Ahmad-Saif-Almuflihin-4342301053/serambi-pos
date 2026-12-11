package catalog

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/db"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/db/sqlc"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrProductNotFound = errors.New("barang tidak ditemukan")
	ErrBatchNotFound   = errors.New("batch tidak ditemukan")
	ErrDuplicateSKU    = errors.New("SKU atau barcode sudah digunakan")
)

// UnitPayload matches the frontend product unit JSON structure.
type UnitPayload struct {
	Unit            string   `json:"unit"`
	Conversion      float64  `json:"conversion"`
	Barcode         *string  `json:"barcode"`
	RetailPrice     int64    `json:"retail_price"`
	WholesaleMinQty *float64 `json:"wholesale_min_qty"`
	WholesalePrice  *int64   `json:"wholesale_price"`
}

// BatchInput is used when creating/editing product batches.
type BatchInput struct {
	Code         string  `json:"code"`
	ExpiryDate   string  `json:"expiry_date"`
	RemainingQty float64 `json:"remaining_qty"`
	UnitCost     float64 `json:"unit_cost"`
	SellPrice    *int64  `json:"sell_price,omitempty"`
	Notes        string  `json:"notes"`
	ReceivedAt   string  `json:"received_at,omitempty"`
}

// BatchPublicView omits unit_cost for STAFF.
type BatchPublicView struct {
	Code         string  `json:"code"`
	ExpiryDate   string  `json:"expiry_date"`
	RemainingQty float64 `json:"remaining_qty"`
	SellPrice    *int64  `json:"sell_price,omitempty"`
	Notes        string  `json:"notes"`
	ReceivedAt   string  `json:"received_at"`
}

// BatchOwnerView includes unit_cost for OWNER/MANAGER.
type BatchOwnerView struct {
	BatchPublicView
	UnitCost float64 `json:"unit_cost"`
}

// ProductPublicView omits cost_price and batch unit_cost for STAFF.
type ProductPublicView struct {
	ID          string            `json:"id"`
	SKU         string            `json:"sku"`
	Alias       string            `json:"alias"`
	Name        string            `json:"name"`
	Rack        string            `json:"rack"`
	BaseUnit    string            `json:"base_unit"`
	Stock       float64           `json:"stock"`
	MinStock    float64           `json:"min_stock"`
	TrackExpiry bool              `json:"track_expiry"`
	PhotoURL    string            `json:"photo_url"`
	IsActive    bool              `json:"is_active"`
	IsAudited   bool              `json:"is_audited"`
	Batches     []BatchPublicView `json:"batches"`
	Units       []UnitPayload     `json:"units"`
}

// ProductOwnerView includes cost_price and batch unit_cost for OWNER/MANAGER.
type ProductOwnerView struct {
	ID          string           `json:"id"`
	SKU         string           `json:"sku"`
	Alias       string           `json:"alias"`
	Name        string           `json:"name"`
	Rack        string           `json:"rack"`
	BaseUnit    string           `json:"base_unit"`
	Stock       float64          `json:"stock"`
	MinStock    float64          `json:"min_stock"`
	CostPrice   float64          `json:"cost_price"`
	TrackExpiry bool             `json:"track_expiry"`
	PhotoURL    string           `json:"photo_url"`
	IsActive    bool             `json:"is_active"`
	IsAudited   bool             `json:"is_audited"`
	Batches     []BatchOwnerView `json:"batches"`
	Units       []UnitPayload    `json:"units"`
}

// ProductFieldChangeView is a single entry in a product's field-change history.
type ProductFieldChangeView struct {
	ID            string `json:"id"`
	FieldName     string `json:"field_name"`
	OldValue      string `json:"old_value"`
	NewValue      string `json:"new_value"`
	ActorID       string `json:"actor_id"`
	SourceContext string `json:"source_context"`
	CreatedAt     string `json:"created_at"`
}

// QuickEditInput is the payload for the "Cek Cepat Barang" quick edit:
// perbaiki HPP/modal, harga jual (satuan terpilih), dan stok saat ini.
type QuickEditInput struct {
	UnitName    string  `json:"unit_name"`
	CostPrice   float64 `json:"cost_price"`
	RetailPrice int64   `json:"retail_price"`
	Stock       float64 `json:"stock"`
}

// SaveProductInput covers both CreateProduct and UpdateProduct payloads.
type SaveProductInput struct {
	SKU         string        `json:"sku"`
	Alias       string        `json:"alias"`
	Name        string        `json:"name"`
	Rack        string        `json:"rack"`
	CostPrice   float64       `json:"cost_price"`
	Stock       float64       `json:"stock"`
	MinStock    float64       `json:"min_stock"`
	TrackExpiry bool          `json:"track_expiry"`
	PhotoURL    string        `json:"photo_url"`
	IsActive    *bool         `json:"is_active,omitempty"`
	Units       []UnitPayload `json:"units"`
	Batches     []BatchInput  `json:"batches"`
}

// StockInInput handles multi-unit restock conversions.
type StockInInput struct {
	UnitName     string  `json:"unit_name"`
	Qty          float64 `json:"qty"`
	UnitBuyPrice int64   `json:"unit_buy_price"`
	SellPrice    int64   `json:"sell_price"`
	ExpiryDate   string  `json:"expiry_date"`
	Notes        string  `json:"notes"`
}

// WriteOffInput handles batch expiry/damage removal or supplier returns.
type WriteOffInput struct {
	BatchCode string  `json:"batch_code"`
	Qty       float64 `json:"qty"`
	Type      string  `json:"type"` // EXPIRED_DAMAGED | RETURN_SUPPLIER
	Reason    string  `json:"reason"`
}

// WriteOffResult summarizes a completed batch write-off.
type WriteOffResult struct {
	ProductID  string  `json:"product_id"`
	BatchCode  string  `json:"batch_code"`
	Type       string  `json:"type"`
	Qty        float64 `json:"qty"`
	LossAmount int64   `json:"loss_amount"`
	NewStock   float64 `json:"new_stock"`
}

// Service manages tenant-scoped products, units, FEFO batches, stock-in, and write-offs.
type Service struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
	store   storage.Store
}

// NewService constructs a catalog Service.
func NewService(pool *pgxpool.Pool, store storage.Store) *Service {
	return &Service{
		pool:    pool,
		queries: sqlc.New(pool),
		store:   store,
	}
}

// catalogIndex holds the tenant-wide product, unit, and batch rows used to compose list responses.
type catalogIndex struct {
	prods         []sqlc.Product
	unitsByProd   map[string][]UnitPayload
	batchesByProd map[string][]sqlc.ProductBatch
}

// loadCatalogIndex fetches products, units, and batches for a tenant and groups the children by product ID.
func (s *Service) loadCatalogIndex(ctx context.Context, tenantID pgtype.UUID) (*catalogIndex, error) {
	prods, err := s.queries.ListProductsByTenant(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list products: %w", err)
	}
	units, err := s.queries.ListProductUnitsByTenant(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list units: %w", err)
	}
	batches, err := s.queries.ListProductBatchesByTenant(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list batches: %w", err)
	}

	idx := &catalogIndex{
		prods:         prods,
		unitsByProd:   make(map[string][]UnitPayload),
		batchesByProd: make(map[string][]sqlc.ProductBatch),
	}
	for _, u := range units {
		pid := u.ProductID.String()
		idx.unitsByProd[pid] = append(idx.unitsByProd[pid], toUnitPayload(u))
	}
	for _, b := range batches {
		pid := b.ProductID.String()
		idx.batchesByProd[pid] = append(idx.batchesByProd[pid], b)
	}
	return idx, nil
}

// sortBatchesFEFO orders batches in place by earliest expiry, then earliest receipt.
func sortBatchesFEFO(batches []sqlc.ProductBatch) {
	sort.SliceStable(batches, func(i, j int) bool {
		return batchFEFOLess(batches[i], batches[j])
	})
}

// batchFEFOLess reports whether a must be consumed before b: dated batches first, then oldest receipt.
func batchFEFOLess(a, b sqlc.ProductBatch) bool {
	if a.ExpiryDate.Valid != b.ExpiryDate.Valid {
		return a.ExpiryDate.Valid
	}
	if a.ExpiryDate.Valid && !a.ExpiryDate.Time.Equal(b.ExpiryDate.Time) {
		return a.ExpiryDate.Time.Before(b.ExpiryDate.Time)
	}
	return a.ReceivedAt.Time.Before(b.ReceivedAt.Time)
}

// productPhotoURL resolves a stored photo key to a public URL, falling back to the raw key.
func (s *Service) productPhotoURL(key string) string {
	if s.store != nil && key != "" {
		return s.store.PublicURL(key)
	}
	return key
}

// buildProductView assembles the owner view (with HPP) or the redacted public view for one product.
func buildProductView(p sqlc.Product, pid string, uList []UnitPayload, rawBatches []sqlc.ProductBatch, photoURL string, isMgmt bool) any {
	if isMgmt {
		ownerBatches := make([]BatchOwnerView, 0, len(rawBatches))
		for _, b := range rawBatches {
			ownerBatches = append(ownerBatches, BatchOwnerView{
				BatchPublicView: toPublicBatch(b),
				UnitCost:        db.FloatFromNumeric(b.UnitCost),
			})
		}
		return ProductOwnerView{
			ID:          pid,
			SKU:         p.Sku,
			Alias:       p.Alias,
			Name:        p.Name,
			Rack:        p.RackLocation,
			BaseUnit:    p.BaseUnit,
			Stock:       db.FloatFromNumeric(p.CurrentStock),
			MinStock:    db.FloatFromNumeric(p.MinStock),
			CostPrice:   db.FloatFromNumeric(p.CostPrice),
			TrackExpiry: p.TrackExpiry,
			PhotoURL:    photoURL,
			IsActive:    p.IsActive,
			IsAudited:   p.IsAudited,
			Batches:     ownerBatches,
			Units:       uList,
		}
	}

	pubBatches := make([]BatchPublicView, 0, len(rawBatches))
	for _, b := range rawBatches {
		pubBatches = append(pubBatches, toPublicBatch(b))
	}
	return ProductPublicView{
		ID:          pid,
		SKU:         p.Sku,
		Alias:       p.Alias,
		Name:        p.Name,
		Rack:        p.RackLocation,
		BaseUnit:    p.BaseUnit,
		Stock:       db.FloatFromNumeric(p.CurrentStock),
		MinStock:    db.FloatFromNumeric(p.MinStock),
		TrackExpiry: p.TrackExpiry,
		PhotoURL:    photoURL,
		IsActive:    p.IsActive,
		IsAudited:   p.IsAudited,
		Batches:     pubBatches,
		Units:       uList,
	}
}

// ListProducts loads tenant products with units and FEFO batches, redacting all HPP fields for STAFF.
func (s *Service) ListProducts(ctx context.Context, tenantID pgtype.UUID, role string) ([]any, string, error) {
	idx, err := s.loadCatalogIndex(ctx, tenantID)
	if err != nil {
		return nil, "", err
	}

	isMgmt := isManagementRole(role)
	out := make([]any, 0, len(idx.prods))

	for _, p := range idx.prods {
		pid := p.ID.String()
		uList := idx.unitsByProd[pid]
		if uList == nil {
			uList = []UnitPayload{}
		}
		rawBatches := idx.batchesByProd[pid]
		sortBatchesFEFO(rawBatches)
		out = append(out, buildProductView(p, pid, uList, rawBatches, s.productPhotoURL(p.PhotoKey), isMgmt))
	}

	etag, err := s.ProductsETag(ctx, tenantID, role)
	if err != nil {
		return nil, "", err
	}
	return out, etag, nil
}

// ProductsETag computes a lightweight, role-aware ETag from a per-tenant catalog fingerprint.
func (s *Service) ProductsETag(ctx context.Context, tenantID pgtype.UUID, role string) (string, error) {
	fp, err := s.queries.GetCatalogFingerprintByTenant(ctx, tenantID)
	if err != nil {
		return "", fmt.Errorf("catalog fingerprint: %w", err)
	}
	prefix := "staff"
	if isManagementRole(role) {
		prefix = "mgmt"
	}
	raw := fmt.Sprintf("v2|%s|%d|%d|%d|%d", prefix, fp.ProductCount, fingerprintUnixNano(fp.MaxUpdatedAt), fp.UnitCount, fp.BatchCount)
	sum := sha256.Sum256([]byte(raw))
	return `"` + hex.EncodeToString(sum[:12]) + `"`, nil
}

// CreateProduct inserts a new product, its multi-units, and optional expiry batches atomically.
func (s *Service) CreateProduct(ctx context.Context, tenantID, actorID pgtype.UUID, in SaveProductInput) (ProductOwnerView, error) {
	draft, err := s.prepareNewProduct(ctx, tenantID, in)
	if err != nil {
		return ProductOwnerView{}, err
	}
	prodID, err := s.insertNewProduct(ctx, tenantID, actorID, draft)
	if err != nil {
		return ProductOwnerView{}, err
	}
	return s.findOwnerProduct(ctx, tenantID, prodID)
}

// newProductDraft carries the validated input, resolved defaults, and strangle
// mode for the CreateProduct insert phase.
type newProductDraft struct {
	in       SaveProductInput
	name     string
	baseUnit string
	units    []UnitPayload
	stock    float64
	sku      string
	rack     string
	isActive bool
	mode     strangleMode
}

// prepareNewProduct validates the raw input, reports shadow findings, applies
// enforce-mode normalization, and resolves stock and field defaults.
func (s *Service) prepareNewProduct(ctx context.Context, tenantID pgtype.UUID, in SaveProductInput) (newProductDraft, error) {
	mode := catalogStrangleMode()
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return newProductDraft{}, errors.New("nama barang wajib diisi")
	}

	if mode.active() {
		s.reportShadowFindings("create product", s.productFindings(ctx, tenantID, pgtype.UUID{}, in, mode))
	}
	if mode.enforcing() {
		in = normalizeSaveProductInput(in)
		name = in.Name
	}

	baseUnit, cleanUnits, err := validateUnits(in.Units)
	if err != nil {
		return newProductDraft{}, err
	}

	sku, rack, isActive := applyNewProductDefaults(in, name)

	return newProductDraft{
		in:       in,
		name:     name,
		baseUnit: baseUnit,
		units:    cleanUnits,
		stock:    initialStockOf(in),
		sku:      sku,
		rack:     rack,
		isActive: isActive,
		mode:     mode,
	}, nil
}

// initialStockOf resolves the opening stock: the manual value, or the sum of
// rounded batch remainders when the product tracks expiry batches.
func initialStockOf(in SaveProductInput) float64 {
	stock := math.Max(0, roundQty3(in.Stock))
	if in.TrackExpiry && len(in.Batches) > 0 {
		stock = 0
		for _, b := range in.Batches {
			stock += math.Max(0, roundQty3(b.RemainingQty))
		}
		stock = roundQty3(stock)
	}
	return stock
}

// applyNewProductDefaults resolves the SKU (generated when blank), rack
// location (default "RAK A1"), and active flag from the pointer input.
func applyNewProductDefaults(in SaveProductInput, name string) (string, string, bool) {
	sku := strings.ToUpper(strings.TrimSpace(in.SKU))
	if sku == "" {
		sku = generateSKU(name)
	}
	rack := strings.ToUpper(strings.TrimSpace(in.Rack))
	if rack == "" {
		rack = "RAK A1"
	}
	isActive := true
	if in.IsActive != nil {
		isActive = *in.IsActive
	}
	return sku, rack, isActive
}

// insertNewProduct persists the product, its units, and optional batches in a
// single transaction, recording the opening stock movement when stock > 0.
func (s *Service) insertNewProduct(ctx context.Context, tenantID, actorID pgtype.UUID, d newProductDraft) (pgtype.UUID, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("begin create product: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	prod, err := q.CreateProduct(ctx, sqlc.CreateProductParams{
		TenantID:     tenantID,
		Sku:          d.sku,
		Alias:        strings.TrimSpace(d.in.Alias),
		Name:         d.name,
		RackLocation: d.rack,
		BaseUnit:     d.baseUnit,
		CostPrice:    db.NumericFromFloat(d.in.CostPrice, 4),
		CurrentStock: db.NumericFromFloat(d.stock, 3),
		MinStock:     db.NumericFromFloat(math.Max(0, roundQty3(d.in.MinStock)), 3),
		TrackExpiry:  d.in.TrackExpiry,
		PhotoKey:     strings.TrimSpace(d.in.PhotoURL),
		IsActive:     d.isActive,
	})
	if err != nil {
		return pgtype.UUID{}, asDuplicateSKUErr(err, "create product")
	}

	if err := syncUnits(ctx, q, tenantID, prod.ID, d.units); err != nil {
		return pgtype.UUID{}, asDuplicateSKUErr(err, "")
	}

	if len(d.in.Batches) > 0 {
		if err := replaceBatches(ctx, q, tenantID, prod.ID, d.in.CostPrice, d.in.Batches, d.mode); err != nil {
			return pgtype.UUID{}, err
		}
	}

	if d.stock > 0 {
		_, _ = q.InsertStockMovement(ctx, sqlc.InsertStockMovementParams{
			TenantID:     tenantID,
			ProductID:    prod.ID,
			MovementType: "STOCK_IN",
			QtyDelta:     db.NumericFromFloat(d.stock, 3),
			UnitCost:     db.NumericFromFloat(d.in.CostPrice, 4),
			Reason:       "Stok awal barang baru",
			CreatedBy:    actorID,
		})
	}

	if err := tx.Commit(ctx); err != nil {
		return pgtype.UUID{}, fmt.Errorf("commit create product: %w", err)
	}
	return prod.ID, nil
}

// asDuplicateSKUErr maps a unique-constraint violation to ErrDuplicateSKU.
// Non-duplicate errors are returned raw when op is empty, otherwise wrapped
// as "<op>: <err>".
func asDuplicateSKUErr(err error, op string) error {
	if isUniqueErr(err) {
		return ErrDuplicateSKU
	}
	if op == "" {
		return err
	}
	return fmt.Errorf("%s: %w", op, err)
}

// UpdateProduct updates product metadata, units (preserving unit IDs for FK integrity), and batches.
// Setiap perubahan field material dicatat ke product_field_changes dengan actor_id dan source_context,
// dan status audit barang direset agar diverifikasi ulang.
func (s *Service) UpdateProduct(ctx context.Context, tenantID, actorID, productID pgtype.UUID, in SaveProductInput) (ProductOwnerView, error) {
	name, in, mode, err := s.prepareUpdateInput(ctx, tenantID, productID, in)
	if err != nil {
		return ProductOwnerView{}, err
	}

	baseUnit, cleanUnits, err := validateUnits(in.Units)
	if err != nil {
		return ProductOwnerView{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ProductOwnerView{}, fmt.Errorf("begin update product: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	existing, existingUnits, err := lockUpdateProduct(ctx, q, tenantID, productID)
	if err != nil {
		return ProductOwnerView{}, err
	}

	stock, rack, isActive := resolveUpdateFields(in, existing)

	if err := persistUpdate(ctx, q, tenantID, productID, actorID, existing, existingUnits, in, name, baseUnit, rack, stock, isActive); err != nil {
		return ProductOwnerView{}, err
	}

	if err := applyUpdateChildren(ctx, q, tenantID, productID, in, cleanUnits, mode); err != nil {
		return ProductOwnerView{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ProductOwnerView{}, fmt.Errorf("commit update product: %w", err)
	}
	return s.findOwnerProduct(ctx, tenantID, productID)
}

// prepareUpdateInput memvalidasi nama barang, menjalankan pemeriksaan shadow
// (mode active) dan normalisasi payload (mode enforce) sebelum transaksi dibuka.
func (s *Service) prepareUpdateInput(ctx context.Context, tenantID, productID pgtype.UUID, in SaveProductInput) (string, SaveProductInput, strangleMode, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return "", in, "", errors.New("nama barang wajib diisi")
	}

	mode := catalogStrangleMode()
	if mode.active() {
		s.reportShadowFindings("update product", s.productFindings(ctx, tenantID, productID, in, mode))
	}
	if mode.enforcing() {
		in = normalizeSaveProductInput(in)
		name = in.Name
	}
	return name, in, mode, nil
}

// lockUpdateProduct mengunci row produk (FOR UPDATE) lalu memuat satuan lama
// sebagai snapshot pembanding audit.
func lockUpdateProduct(ctx context.Context, q *sqlc.Queries, tenantID, productID pgtype.UUID) (sqlc.Product, []sqlc.ProductUnit, error) {
	existing, err := q.LockProductByID(ctx, sqlc.LockProductByIDParams{
		ID:       productID,
		TenantID: tenantID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Product{}, nil, ErrProductNotFound
		}
		return sqlc.Product{}, nil, fmt.Errorf("lock product: %w", err)
	}

	existingUnits, err := q.ListProductUnitsByProduct(ctx, sqlc.ListProductUnitsByProductParams{
		TenantID:  tenantID,
		ProductID: productID,
	})
	if err != nil {
		return sqlc.Product{}, nil, fmt.Errorf("list existing units: %w", err)
	}
	return existing, existingUnits, nil
}

// resolveUpdateFields menurunkan stok, rak, dan status aktif dari payload baru
// dengan fallback ke nilai row terkunci.
func resolveUpdateFields(in SaveProductInput, existing sqlc.Product) (stock float64, rack string, isActive bool) {
	stock = db.FloatFromNumeric(existing.CurrentStock)
	if in.TrackExpiry || len(in.Batches) > 0 {
		stock = 0
		for _, b := range in.Batches {
			stock += math.Max(0, roundQty3(b.RemainingQty))
		}
		stock = roundQty3(stock)
	}

	rack = strings.ToUpper(strings.TrimSpace(in.Rack))
	if rack == "" {
		rack = existing.RackLocation
	}

	isActive = existing.IsActive
	if in.IsActive != nil {
		isActive = *in.IsActive
	}
	return stock, rack, isActive
}

// updateProductParams merakit parameter update row produk dari nilai yang sudah
// diresolusi agar pemetaan kolom tetap eksplisit.
func updateProductParams(productID, tenantID pgtype.UUID, in SaveProductInput, name, baseUnit, rack string, stock float64, isActive bool) sqlc.UpdateProductParams {
	return sqlc.UpdateProductParams{
		ID:           productID,
		TenantID:     tenantID,
		Alias:        strings.TrimSpace(in.Alias),
		Name:         name,
		RackLocation: rack,
		BaseUnit:     baseUnit,
		CostPrice:    db.NumericFromFloat(in.CostPrice, 4),
		CurrentStock: db.NumericFromFloat(stock, 3),
		MinStock:     db.NumericFromFloat(math.Max(0, roundQty3(in.MinStock)), 3),
		TrackExpiry:  in.TrackExpiry,
		PhotoKey:     strings.TrimSpace(in.PhotoURL),
		IsActive:     isActive,
	}
}

// persistUpdate menulis row produk, mencatat perubahan field material, lalu
// mereset flag audit bila ada perubahan.
func persistUpdate(ctx context.Context, q *sqlc.Queries, tenantID, productID, actorID pgtype.UUID, existing sqlc.Product, existingUnits []sqlc.ProductUnit, in SaveProductInput, name, baseUnit, rack string, stock float64, isActive bool) error {
	if _, err := q.UpdateProduct(ctx, updateProductParams(productID, tenantID, in, name, baseUnit, rack, stock, isActive)); err != nil {
		return fmt.Errorf("update product: %w", err)
	}

	if recordProductFieldChanges(ctx, q, tenantID, productID, actorID, existing, in, stock, isActive, existingUnits) {
		if _, err := q.MarkProductAudited(ctx, sqlc.MarkProductAuditedParams{
			ID:        productID,
			TenantID:  tenantID,
			IsAudited: false,
			AuditedBy: pgtype.UUID{},
		}); err != nil {
			return fmt.Errorf("reset audit flag: %w", err)
		}
	}
	return nil
}

// applyUpdateChildren menyinkronkan satuan jual dan, bila barang melacak
// kedaluwarsa, mengganti seluruh batch milik produk.
func applyUpdateChildren(ctx context.Context, q *sqlc.Queries, tenantID, productID pgtype.UUID, in SaveProductInput, cleanUnits []UnitPayload, mode strangleMode) error {
	if err := syncUnits(ctx, q, tenantID, productID, cleanUnits); err != nil {
		if isUniqueErr(err) {
			return ErrDuplicateSKU
		}
		return err
	}

	if in.TrackExpiry || len(in.Batches) > 0 {
		if err := q.DeleteProductBatchesByProduct(ctx, sqlc.DeleteProductBatchesByProductParams{
			TenantID:  tenantID,
			ProductID: productID,
		}); err != nil {
			return fmt.Errorf("clear batches: %w", err)
		}
		if err := replaceBatches(ctx, q, tenantID, productID, in.CostPrice, in.Batches, mode); err != nil {
			return err
		}
	}
	return nil
}

// logProductFieldChange mencatat satu perubahan field barang ke product_field_changes.
// Mengembalikan true bila nilai benar-benar berubah.
func logProductFieldChange(
	ctx context.Context,
	q *sqlc.Queries,
	tenantID, productID, actorID pgtype.UUID,
	field, oldValue, newValue, sourceContext string,
) bool {
	if oldValue == newValue {
		return false
	}
	_, _ = q.InsertProductFieldChange(ctx, sqlc.InsertProductFieldChangeParams{
		TenantID:      tenantID,
		ProductID:     productID,
		FieldName:     field,
		OldValue:      oldValue,
		NewValue:      newValue,
		ActorID:       actorID,
		SourceContext: sourceContext,
	})
	return true
}

// recordProductFieldChanges membandingkan snapshot lama (row terkunci) dengan input
// baru dan menuliskan setiap field material yang berubah beserta actor_id.
func recordProductFieldChanges(
	ctx context.Context,
	q *sqlc.Queries,
	tenantID, productID, actorID pgtype.UUID,
	existing sqlc.Product,
	in SaveProductInput,
	newStock float64,
	newIsActive bool,
	existingUnits []sqlc.ProductUnit,
) bool {
	const source = "product_update"
	changed := false
	if logProductFieldChange(ctx, q, tenantID, productID, actorID, "cost_price",
		formatNum(existing.CostPrice, 4), formatNum(db.NumericFromFloat(in.CostPrice, 4), 4), source) {
		changed = true
	}
	if logProductFieldChange(ctx, q, tenantID, productID, actorID, "current_stock",
		formatNum(existing.CurrentStock, 3), formatNum(db.NumericFromFloat(newStock, 3), 3), source) {
		changed = true
	}
	if logProductFieldChange(ctx, q, tenantID, productID, actorID, "min_stock",
		formatNum(existing.MinStock, 3), formatNum(db.NumericFromFloat(math.Max(0, roundQty3(in.MinStock)), 3), 3), source) {
		changed = true
	}
	if logProductFieldChange(ctx, q, tenantID, productID, actorID, "is_active",
		strconv.FormatBool(existing.IsActive), strconv.FormatBool(newIsActive), source) {
		changed = true
	}
	for _, u := range in.Units {
		unitName := normalizeUnitName(u.Unit)
		oldRetail := ""
		for _, eu := range existingUnits {
			if normalizeUnitName(eu.UnitName) == unitName {
				oldRetail = strconv.FormatInt(eu.RetailPrice, 10)
				break
			}
		}
		if logProductFieldChange(ctx, q, tenantID, productID, actorID, "retail_price:"+unitName,
			oldRetail, strconv.FormatInt(u.RetailPrice, 10), source) {
			changed = true
		}
	}
	return changed
}

func formatNum(n pgtype.Numeric, prec int) string {
	return strconv.FormatFloat(db.FloatFromNumeric(n), 'f', prec, 64)
}

// quickEditSources maps the allowed source_context values of Cek Cepat Barang.
var quickEditSources = map[string]bool{
	"pos_quick_edit":          true,
	"qr_order_quick_edit":     true,
	"gacha_quick_edit":        true,
	"stock_in_quick_edit":     true,
	"product_edit_quick_edit": true,
}

// QuickEditProduct runs the "Cek Cepat Barang" flow in one atomic transaction:
// updates HPP/modal, harga jual (satuan terpilih), dan stok saat ini; logs the
// diff of each changed field to product_field_changes with actor_id and
// source_context; records an ADJUSTMENT stock movement when the stock changes;
// and marks the product is_audited=true, audited_at=NOW(), audited_by=actor.
func (s *Service) QuickEditProduct(
	ctx context.Context,
	tenantID, actorID, productID pgtype.UUID,
	in QuickEditInput,
	sourceContext string,
) (ProductOwnerView, error) {
	source := resolveQuickEditSource(sourceContext)
	if err := validateQuickEditInput(in); err != nil {
		return ProductOwnerView{}, err
	}
	stock := math.Max(0, roundQty3(in.Stock))

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ProductOwnerView{}, fmt.Errorf("begin quick edit: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	existing, units, err := lockStockInProduct(ctx, q, tenantID, productID)
	if err != nil {
		return ProductOwnerView{}, err
	}

	// Harga jual diterapkan pada satuan yang diminta (default: satuan dasar).
	unitIdx, unitName := resolveQuickEditUnit(units, in.UnitName)

	target := quickEditTarget{
		tenantID:  tenantID,
		productID: productID,
		actorID:   actorID,
		existing:  existing,
		units:     units,
		unitIdx:   unitIdx,
		unitName:  unitName,
		stock:     stock,
		cost:      roundCost4(in.CostPrice),
		source:    source,
	}
	if err := applyQuickEditChanges(ctx, q, target, in); err != nil {
		return ProductOwnerView{}, err
	}

	if _, err := q.MarkProductAudited(ctx, sqlc.MarkProductAuditedParams{
		ID:        productID,
		TenantID:  tenantID,
		IsAudited: true,
		AuditedBy: actorID,
	}); err != nil {
		return ProductOwnerView{}, fmt.Errorf("mark audited: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return ProductOwnerView{}, fmt.Errorf("commit quick edit: %w", err)
	}
	return s.findOwnerProduct(ctx, tenantID, productID)
}

// resolveQuickEditSource menormalkan source_context Cek Cepat Barang dan
// memfallback ke "pos_quick_edit" bila nilai tidak ada di daftar sumber resmi.
func resolveQuickEditSource(sourceContext string) string {
	source := strings.TrimSpace(sourceContext)
	if !quickEditSources[source] {
		return "pos_quick_edit"
	}
	return source
}

// validateQuickEditInput menolak nilai HPP/modal negatif sebelum transaksi dibuka.
func validateQuickEditInput(in QuickEditInput) error {
	if in.CostPrice < 0 {
		return errors.New("HPP/modal tidak boleh negatif")
	}
	return nil
}

// resolveQuickEditUnit mencari satuan yang diminta (default: satuan dasar/urutan
// pertama). Index -1 berarti produk belum punya satuan terdaftar.
func resolveQuickEditUnit(units []sqlc.ProductUnit, requestedName string) (int, string) {
	requested := normalizeUnitName(requestedName)
	unitIdx := -1
	for i := range units {
		if requested == "" || normalizeUnitName(units[i].UnitName) == requested {
			unitIdx = i
			break
		}
	}
	if unitIdx == -1 && len(units) > 0 {
		unitIdx = 0
	}
	if unitIdx < 0 {
		return unitIdx, ""
	}
	return unitIdx, normalizeUnitName(units[unitIdx].UnitName)
}

// quickEditTarget menyimpan snapshot row terkunci beserta nilai turunan
// "Cek Cepat Barang" agar langkah-langkahnya cukup membawa sedikit parameter.
type quickEditTarget struct {
	tenantID  pgtype.UUID
	productID pgtype.UUID
	actorID   pgtype.UUID
	existing  sqlc.Product
	units     []sqlc.ProductUnit
	unitIdx   int
	unitName  string
	stock     float64
	cost      float64
	source    string
}

// applyQuickEditChanges menjalankan seluruh penulisan data quick edit di dalam
// transaksi aktif: update stok & HPP, harga jual satuan, lalu kartu stok.
func applyQuickEditChanges(ctx context.Context, q *sqlc.Queries, t quickEditTarget, in QuickEditInput) error {
	if err := applyQuickEditStockAndCost(ctx, q, t); err != nil {
		return err
	}
	if err := applyQuickEditRetailPrice(ctx, q, t, in.RetailPrice); err != nil {
		return err
	}
	return applyQuickEditStockMovement(ctx, q, t)
}

// applyQuickEditStockAndCost memperbarui stok & HPP produk dan mencatat audit
// log kedua field tersebut (log hanya ditulis bila nilainya benar-benar berubah).
func applyQuickEditStockAndCost(ctx context.Context, q *sqlc.Queries, t quickEditTarget) error {
	if _, err := q.UpdateProductStockAndCost(ctx, sqlc.UpdateProductStockAndCostParams{
		ID:           t.productID,
		TenantID:     t.tenantID,
		CurrentStock: db.NumericFromFloat(t.stock, 3),
		CostPrice:    db.NumericFromFloat(t.cost, 4),
	}); err != nil {
		return fmt.Errorf("update stock & cost: %w", err)
	}

	logProductFieldChange(ctx, q, t.tenantID, t.productID, t.actorID, "cost_price",
		formatNum(t.existing.CostPrice, 4), formatNum(db.NumericFromFloat(t.cost, 4), 4), t.source)
	logProductFieldChange(ctx, q, t.tenantID, t.productID, t.actorID, "current_stock",
		formatNum(t.existing.CurrentStock, 3), formatNum(db.NumericFromFloat(t.stock, 3), 3), t.source)
	return nil
}

// applyQuickEditRetailPrice memperbarui harga jual pada satuan yang diminta
// (hanya bila bernilai > 0 dan berbeda dari harga lama) beserta audit lognya.
func applyQuickEditRetailPrice(ctx context.Context, q *sqlc.Queries, t quickEditTarget, retailPrice int64) error {
	if t.unitIdx < 0 || retailPrice <= 0 || retailPrice == t.units[t.unitIdx].RetailPrice {
		return nil
	}
	if err := q.UpdateProductUnitRetailPrice(ctx, sqlc.UpdateProductUnitRetailPriceParams{
		ID:          t.units[t.unitIdx].ID,
		TenantID:    t.tenantID,
		ProductID:   t.productID,
		RetailPrice: retailPrice,
	}); err != nil {
		return fmt.Errorf("update unit retail price: %w", err)
	}
	logProductFieldChange(ctx, q, t.tenantID, t.productID, t.actorID, "retail_price:"+t.unitName,
		strconv.FormatInt(t.units[t.unitIdx].RetailPrice, 10), strconv.FormatInt(retailPrice, 10), t.source)
	return nil
}

// applyQuickEditStockMovement mencatat kartu stok ADJUSTMENT hanya bila stok
// efektif berubah terhadap snapshot row terkunci.
func applyQuickEditStockMovement(ctx context.Context, q *sqlc.Queries, t quickEditTarget) error {
	oldStock := db.FloatFromNumeric(t.existing.CurrentStock)
	if math.Abs(t.stock-oldStock) <= 0.0001 {
		return nil
	}
	if _, err := q.InsertStockMovement(ctx, sqlc.InsertStockMovementParams{
		TenantID:     t.tenantID,
		ProductID:    t.productID,
		MovementType: "ADJUSTMENT",
		QtyDelta:     db.NumericFromFloat(roundQty3(t.stock-oldStock), 3),
		UnitCost:     db.NumericFromFloat(t.cost, 4),
		Reason:       "Cek Cepat Barang (" + t.source + ")",
		CreatedBy:    t.actorID,
	}); err != nil {
		return fmt.Errorf("insert stock movement: %w", err)
	}
	return nil
}

// ListProductFieldChanges returns the field-change history of one product
// (newest first) for display on the product detail/edit page.
func (s *Service) ListProductFieldChanges(ctx context.Context, tenantID, productID pgtype.UUID) ([]ProductFieldChangeView, error) {
	rows, err := s.queries.ListProductFieldChangesByProduct(ctx, sqlc.ListProductFieldChangesByProductParams{
		TenantID:  tenantID,
		ProductID: productID,
	})
	if err != nil {
		return nil, fmt.Errorf("list product field changes: %w", err)
	}
	out := make([]ProductFieldChangeView, 0, len(rows))
	for _, r := range rows {
		view := ProductFieldChangeView{
			ID:            r.ID.String(),
			FieldName:     r.FieldName,
			OldValue:      r.OldValue,
			NewValue:      r.NewValue,
			SourceContext: r.SourceContext,
		}
		if r.ActorID.Valid {
			view.ActorID = r.ActorID.String()
		}
		if r.CreatedAt.Valid {
			view.CreatedAt = r.CreatedAt.Time.Format(time.RFC3339)
		}
		out = append(out, view)
	}
	return out, nil
}

// StockIn adds converted base-unit stock, creates/updates FEFO batch, updates cost, and emits price alerts if cost increased.
func (s *Service) StockIn(ctx context.Context, tenantID, actorID, productID pgtype.UUID, in StockInInput) (ProductOwnerView, error) {
	if in.Qty <= 0 {
		return ProductOwnerView{}, errors.New("jumlah stok masuk harus > 0")
	}
	mode := catalogStrangleMode()
	if mode.active() {
		s.reportShadowFindings("stock in", stockInFindings(in, mode))
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ProductOwnerView{}, fmt.Errorf("begin stock in: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	prod, units, err := lockStockInProduct(ctx, q, tenantID, productID)
	if err != nil {
		return ProductOwnerView{}, err
	}

	conv, err := s.resolveStockInConversion(in, prod.Name, units, mode)
	if err != nil {
		return ProductOwnerView{}, err
	}

	addedBaseQty := roundQty3(in.Qty * conv)
	oldCost := db.FloatFromNumeric(prod.CostPrice)
	newUnitCost := stockInUnitCost(in, conv, oldCost, mode)

	batchID, err := s.applyStockInUpdates(ctx, q, tenantID, productID, actorID, prod, units, in, addedBaseQty, newUnitCost, mode)
	if err != nil {
		return ProductOwnerView{}, err
	}

	if err := recordStockInMovement(ctx, q, tenantID, actorID, productID, batchID, in.Notes, addedBaseQty, newUnitCost); err != nil {
		return ProductOwnerView{}, err
	}

	raiseStockInPriceAlert(ctx, q, tenantID, productID, prod.Name, prod.BaseUnit, oldCost, newUnitCost)

	if err := tx.Commit(ctx); err != nil {
		return ProductOwnerView{}, fmt.Errorf("commit stock in: %w", err)
	}
	return s.findOwnerProduct(ctx, tenantID, productID)
}

// lockStockInProduct locks the product row and loads its unit conversions inside the active transaction.
func lockStockInProduct(ctx context.Context, q *sqlc.Queries, tenantID, productID pgtype.UUID) (sqlc.Product, []sqlc.ProductUnit, error) {
	prod, err := q.LockProductByID(ctx, sqlc.LockProductByIDParams{
		ID:       productID,
		TenantID: tenantID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Product{}, nil, ErrProductNotFound
		}
		return sqlc.Product{}, nil, fmt.Errorf("lock product: %w", err)
	}

	units, err := q.ListProductUnitsByProduct(ctx, sqlc.ListProductUnitsByProductParams{
		TenantID:  tenantID,
		ProductID: productID,
	})
	if err != nil {
		return sqlc.Product{}, nil, fmt.Errorf("list product units: %w", err)
	}
	return prod, units, nil
}

// resolveStockInConversion maps the requested unit name to its base-unit multiplier.
// Nama satuan dibandingkan dalam bentuk kanonik (huruf besar, satu spasi) supaya
// input kasir " pcs " / "PCS" / "Pcs" tidak jatuh ke konversi 1:1 yang keliru.
// Satuan tak dikenal ditolak pada mode enforce dan dilaporkan sebagai warning pada
// mode shadow; mode off mempertahankan perilaku lama.
func (s *Service) resolveStockInConversion(in StockInInput, prodName string, units []sqlc.ProductUnit, mode strangleMode) (float64, error) {
	requestedUnit := normalizeUnitName(in.UnitName)
	conv := 1.0
	matched := requestedUnit == ""
	for _, u := range units {
		if normalizeUnitName(u.UnitName) == requestedUnit {
			conv = db.FloatFromNumeric(u.ConversionQty)
			matched = true
			break
		}
	}
	if !matched {
		available := make([]string, 0, len(units))
		for _, u := range units {
			available = append(available, u.UnitName)
		}
		msg := fmt.Sprintf("satuan %q tidak dikenal untuk barang %q (satuan tersedia: %s)",
			in.UnitName, prodName, strings.Join(available, ", "))
		if mode.enforcing() {
			return 0, errors.New(msg)
		}
		s.reportShadowFindings("stock in", []string{msg})
	}
	if conv <= 0 {
		conv = 1
	}
	return conv, nil
}

// stockInUnitCost derives the new base-unit HPP from the buy price.
func stockInUnitCost(in StockInInput, conv, oldCost float64, mode strangleMode) float64 {
	if in.UnitBuyPrice <= 0 {
		return oldCost
	}
	perBase := float64(in.UnitBuyPrice) / conv
	if mode.enforcing() {
		// HPP satuan dasar disimpan NUMERIC(14,4); pembulatan rupiah bulat
		// hanya dipertahankan pada mode off/shadow agar perilaku lama sama.
		return roundCost4(perBase)
	}
	return math.Round(perBase)
}

// upsertStockInBatch creates the FEFO batch when the product tracks expiry or an EXP date is supplied.
func (s *Service) upsertStockInBatch(ctx context.Context, q *sqlc.Queries, tenantID, productID pgtype.UUID, trackExpiry bool, in StockInInput, addedBaseQty, newUnitCost float64, mode strangleMode) (pgtype.UUID, error) {
	if !trackExpiry && strings.TrimSpace(in.ExpiryDate) == "" {
		return pgtype.UUID{}, nil
	}
	expDate, err := parseExpiryForMode(in.ExpiryDate, mode)
	if err != nil {
		return pgtype.UUID{}, err
	}
	if trackExpiry && !expDate.Valid {
		return pgtype.UUID{}, errors.New("barang berkadaluarsa wajib diisi tanggal EXP (YYYY-MM-DD atau DD/MM/YYYY)")
	}
	var customSell pgtype.Int8
	if in.SellPrice > 0 {
		customSell = pgtype.Int8{Int64: in.SellPrice, Valid: true}
	}
	code := fmt.Sprintf("IN-%04d", time.Now().UnixMilli()%10000)
	b, err := q.UpsertProductBatch(ctx, sqlc.UpsertProductBatchParams{
		TenantID:        tenantID,
		ProductID:       productID,
		BatchCode:       code,
		ExpiryDate:      expDate,
		InitialQty:      db.NumericFromFloat(addedBaseQty, 3),
		RemainingQty:    db.NumericFromFloat(addedBaseQty, 3),
		UnitCost:        db.NumericFromFloat(newUnitCost, 4),
		CustomSellPrice: customSell,
		Notes:           strings.TrimSpace(in.Notes),
		ReceivedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("create stock batch: %w", err)
	}
	return b.ID, nil
}

// applyStockInRetailPrices propagates the new base sell price to every unit conversion.
func (s *Service) applyStockInRetailPrices(ctx context.Context, q *sqlc.Queries, tenantID, productID, actorID pgtype.UUID, units []sqlc.ProductUnit, sellPrice int64) (bool, error) {
	if sellPrice <= 0 {
		return false, nil
	}
	dirty := false
	for _, u := range units {
		uConv := db.FloatFromNumeric(u.ConversionQty)
		if uConv <= 0 {
			continue
		}
		nextRetail := int64(math.Round(float64(sellPrice) * uConv))
		if err := q.UpdateProductUnitRetailPrice(ctx, sqlc.UpdateProductUnitRetailPriceParams{
			ID:          u.ID,
			TenantID:    tenantID,
			ProductID:   productID,
			RetailPrice: nextRetail,
		}); err != nil {
			return dirty, fmt.Errorf("update unit retail price: %w", err)
		}
		if logProductFieldChange(ctx, q, tenantID, productID, actorID, "retail_price:"+normalizeUnitName(u.UnitName),
			strconv.FormatInt(u.RetailPrice, 10), strconv.FormatInt(nextRetail, 10), "stock_in") {
			dirty = true
		}
	}
	return dirty, nil
}

// applyStockInUpdates persists stock/cost, retail prices, and the audit reset, returning the batch ID.
func (s *Service) applyStockInUpdates(ctx context.Context, q *sqlc.Queries, tenantID, productID, actorID pgtype.UUID, prod sqlc.Product, units []sqlc.ProductUnit, in StockInInput, addedBaseQty, newUnitCost float64, mode strangleMode) (pgtype.UUID, error) {
	batchID, err := s.upsertStockInBatch(ctx, q, tenantID, productID, prod.TrackExpiry, in, addedBaseQty, newUnitCost, mode)
	if err != nil {
		return pgtype.UUID{}, err
	}

	newStock := roundQty3(db.FloatFromNumeric(prod.CurrentStock) + addedBaseQty)
	if _, err := q.UpdateProductStockAndCost(ctx, sqlc.UpdateProductStockAndCostParams{
		ID:           productID,
		TenantID:     tenantID,
		CurrentStock: db.NumericFromFloat(newStock, 3),
		CostPrice:    db.NumericFromFloat(newUnitCost, 4),
	}); err != nil {
		return pgtype.UUID{}, fmt.Errorf("update stock & cost: %w", err)
	}

	auditDirty := logProductFieldChange(ctx, q, tenantID, productID, actorID, "cost_price",
		formatNum(prod.CostPrice, 4), formatNum(db.NumericFromFloat(newUnitCost, 4), 4), "stock_in")

	retailDirty, err := s.applyStockInRetailPrices(ctx, q, tenantID, productID, actorID, units, in.SellPrice)
	if err != nil {
		return pgtype.UUID{}, err
	}
	auditDirty = auditDirty || retailDirty

	if auditDirty {
		if _, err := q.MarkProductAudited(ctx, sqlc.MarkProductAuditedParams{
			ID:        productID,
			TenantID:  tenantID,
			IsAudited: false,
			AuditedBy: pgtype.UUID{},
		}); err != nil {
			return pgtype.UUID{}, fmt.Errorf("reset audit flag: %w", err)
		}
	}
	return batchID, nil
}

// recordStockInMovement writes the STOCK_IN ledger row for this receipt.
func recordStockInMovement(ctx context.Context, q *sqlc.Queries, tenantID, actorID, productID, batchID pgtype.UUID, notes string, addedBaseQty, newUnitCost float64) error {
	if _, err := q.InsertStockMovement(ctx, sqlc.InsertStockMovementParams{
		TenantID:     tenantID,
		ProductID:    productID,
		BatchID:      batchID,
		MovementType: "STOCK_IN",
		QtyDelta:     db.NumericFromFloat(addedBaseQty, 3),
		UnitCost:     db.NumericFromFloat(newUnitCost, 4),
		Reason:       strings.TrimSpace(notes),
		CreatedBy:    actorID,
	}); err != nil {
		return fmt.Errorf("insert stock movement: %w", err)
	}
	return nil
}

// raiseStockInPriceAlert records a best-effort HPP increase alert.
func raiseStockInPriceAlert(ctx context.Context, q *sqlc.Queries, tenantID, productID pgtype.UUID, prodName, baseUnit string, oldCost, newUnitCost float64) {
	if newUnitCost <= oldCost || oldCost <= 0 {
		return
	}
	_, _ = q.InsertPriceAlert(ctx, sqlc.InsertPriceAlertParams{
		TenantID:  tenantID,
		ProductID: productID,
		Message:   fmt.Sprintf("HPP %s naik dari Rp %.0f menjadi Rp %.0f/%s", prodName, oldCost, newUnitCost, baseUnit),
		OldCost:   db.NumericFromFloat(oldCost, 4),
		NewCost:   db.NumericFromFloat(newUnitCost, 4),
	})
}

// WriteOff atomically deducts a specific batch and logs EXPIRED_DAMAGED loss or RETURN_SUPPLIER (0 loss).
func (s *Service) WriteOff(ctx context.Context, tenantID, actorID, productID pgtype.UUID, in WriteOffInput) (WriteOffResult, error) {
	wType, err := validateWriteOff(in)
	if err != nil {
		return WriteOffResult{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return WriteOffResult{}, fmt.Errorf("begin write-off: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	prod, batch, err := lockWriteOffTargets(ctx, q, tenantID, productID, in.BatchCode)
	if err != nil {
		return WriteOffResult{}, err
	}

	qty, newStock, err := applyWriteOffStock(ctx, q, tenantID, productID, prod, batch, in.Qty)
	if err != nil {
		return WriteOffResult{}, err
	}

	movType, lossAmount, unitCost := resolveWriteOffMovement(wType, qty, batch, prod)

	if _, err := q.InsertStockMovement(ctx, sqlc.InsertStockMovementParams{
		TenantID:     tenantID,
		ProductID:    productID,
		BatchID:      batch.ID,
		MovementType: movType,
		QtyDelta:     db.NumericFromFloat(-qty, 3),
		UnitCost:     db.NumericFromFloat(unitCost, 4),
		LossAmount:   lossAmount,
		Reason:       strings.TrimSpace(in.Reason),
		CreatedBy:    actorID,
	}); err != nil {
		return WriteOffResult{}, fmt.Errorf("insert write-off movement: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return WriteOffResult{}, fmt.Errorf("commit write-off: %w", err)
	}

	return WriteOffResult{
		ProductID:  productID.String(),
		BatchCode:  batch.BatchCode,
		Type:       wType,
		Qty:        qty,
		LossAmount: lossAmount,
		NewStock:   newStock,
	}, nil
}

// validateWriteOff normalizes the write-off type and rejects invalid qty/type.
func validateWriteOff(in WriteOffInput) (string, error) {
	if in.Qty <= 0 {
		return "", errors.New("jumlah penarikan harus > 0")
	}
	wType := strings.ToUpper(strings.TrimSpace(in.Type))
	if wType != "EXPIRED_DAMAGED" && wType != "RETURN_SUPPLIER" {
		return "", errors.New("tipe penarikan harus EXPIRED_DAMAGED atau RETURN_SUPPLIER")
	}
	return wType, nil
}

// lockWriteOffTargets locks the product then its batch, mapping missing rows to domain errors.
func lockWriteOffTargets(ctx context.Context, q *sqlc.Queries, tenantID, productID pgtype.UUID, batchCode string) (sqlc.Product, sqlc.ProductBatch, error) {
	prod, err := q.LockProductByID(ctx, sqlc.LockProductByIDParams{
		ID:       productID,
		TenantID: tenantID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Product{}, sqlc.ProductBatch{}, ErrProductNotFound
		}
		return sqlc.Product{}, sqlc.ProductBatch{}, fmt.Errorf("lock product: %w", err)
	}

	batch, err := q.LockProductBatchByCode(ctx, sqlc.LockProductBatchByCodeParams{
		TenantID:  tenantID,
		ProductID: productID,
		BatchCode: strings.TrimSpace(batchCode),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Product{}, sqlc.ProductBatch{}, ErrBatchNotFound
		}
		return sqlc.Product{}, sqlc.ProductBatch{}, fmt.Errorf("lock batch: %w", err)
	}
	return prod, batch, nil
}

// applyWriteOffStock deducts qty from the batch and the product, returning the rounded qty and new stock.
func applyWriteOffStock(ctx context.Context, q *sqlc.Queries, tenantID, productID pgtype.UUID, prod sqlc.Product, batch sqlc.ProductBatch, inQty float64) (float64, float64, error) {
	qty := roundQty3(inQty)
	rem := db.FloatFromNumeric(batch.RemainingQty)
	if qty > rem {
		return 0, 0, fmt.Errorf("stok batch tersisa %.3f, tidak cukup untuk ditarik %.3f", rem, qty)
	}

	nextRem := roundQty3(rem - qty)
	if _, err := q.UpdateProductBatchRemaining(ctx, sqlc.UpdateProductBatchRemainingParams{
		ID:           batch.ID,
		TenantID:     tenantID,
		ProductID:    productID,
		RemainingQty: db.NumericFromFloat(nextRem, 3),
	}); err != nil {
		return 0, 0, fmt.Errorf("update batch remaining: %w", err)
	}

	newStock := math.Max(0, roundQty3(db.FloatFromNumeric(prod.CurrentStock)-qty))
	if _, err := q.UpdateProductStockAndCost(ctx, sqlc.UpdateProductStockAndCostParams{
		ID:           productID,
		TenantID:     tenantID,
		CurrentStock: db.NumericFromFloat(newStock, 3),
		CostPrice:    prod.CostPrice,
	}); err != nil {
		return 0, 0, fmt.Errorf("update product stock: %w", err)
	}
	return qty, newStock, nil
}

// resolveWriteOffMovement picks the movement type, loss amount, and unit cost for a write-off.
func resolveWriteOffMovement(wType string, qty float64, batch sqlc.ProductBatch, prod sqlc.Product) (string, int64, float64) {
	unitCost := db.FloatFromNumeric(batch.UnitCost)
	if unitCost <= 0 {
		unitCost = db.FloatFromNumeric(prod.CostPrice)
	}
	movType := "WRITE_OFF_RETURN"
	var lossAmount int64
	if wType == "EXPIRED_DAMAGED" {
		movType = "WRITE_OFF_DAMAGED"
		lossAmount = int64(math.Round(qty * unitCost))
	}
	return movType, lossAmount, unitCost
}

func (s *Service) findOwnerProduct(ctx context.Context, tenantID, productID pgtype.UUID) (ProductOwnerView, error) {
	p, err := s.queries.GetProductByID(ctx, sqlc.GetProductByIDParams{
		ID:       productID,
		TenantID: tenantID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProductOwnerView{}, ErrProductNotFound
		}
		return ProductOwnerView{}, fmt.Errorf("get product: %w", err)
	}

	units, err := s.queries.ListProductUnitsByProduct(ctx, sqlc.ListProductUnitsByProductParams{
		TenantID:  tenantID,
		ProductID: productID,
	})
	if err != nil {
		return ProductOwnerView{}, fmt.Errorf("list product units: %w", err)
	}

	batches, err := s.queries.ListProductBatchesByProduct(ctx, sqlc.ListProductBatchesByProductParams{
		TenantID:  tenantID,
		ProductID: productID,
	})
	if err != nil {
		return ProductOwnerView{}, fmt.Errorf("list product batches: %w", err)
	}

	uList := make([]UnitPayload, 0, len(units))
	for _, u := range units {
		uList = append(uList, toUnitPayload(u))
	}

	sort.SliceStable(batches, func(i, j int) bool {
		di := batches[i].ExpiryDate
		dj := batches[j].ExpiryDate
		if di.Valid != dj.Valid {
			return di.Valid
		}
		if di.Valid && !di.Time.Equal(dj.Time) {
			return di.Time.Before(dj.Time)
		}
		return batches[i].ReceivedAt.Time.Before(batches[j].ReceivedAt.Time)
	})

	ownerBatches := make([]BatchOwnerView, 0, len(batches))
	for _, b := range batches {
		ownerBatches = append(ownerBatches, BatchOwnerView{
			BatchPublicView: toPublicBatch(b),
			UnitCost:        db.FloatFromNumeric(b.UnitCost),
		})
	}

	photoURL := p.PhotoKey
	if s.store != nil && p.PhotoKey != "" {
		photoURL = s.store.PublicURL(p.PhotoKey)
	}

	return ProductOwnerView{
		ID:          p.ID.String(),
		SKU:         p.Sku,
		Alias:       p.Alias,
		Name:        p.Name,
		Rack:        p.RackLocation,
		BaseUnit:    p.BaseUnit,
		Stock:       db.FloatFromNumeric(p.CurrentStock),
		MinStock:    db.FloatFromNumeric(p.MinStock),
		CostPrice:   db.FloatFromNumeric(p.CostPrice),
		TrackExpiry: p.TrackExpiry,
		PhotoURL:    photoURL,
		IsActive:    p.IsActive,
		IsAudited:   p.IsAudited,
		Batches:     ownerBatches,
		Units:       uList,
	}, nil
}

// toUnitPayload maps a generated sqlc unit row to the frontend JSON shape.
func toUnitPayload(u sqlc.ProductUnit) UnitPayload {
	var barcode *string
	if u.Barcode.Valid {
		v := u.Barcode.String
		barcode = &v
	}
	var wsMin *float64
	if u.WholesaleMinQty.Valid {
		v := db.FloatFromNumeric(u.WholesaleMinQty)
		wsMin = &v
	}
	var wsPrice *int64
	if u.WholesalePrice.Valid {
		v := u.WholesalePrice.Int64
		wsPrice = &v
	}
	return UnitPayload{
		Unit:            u.UnitName,
		Conversion:      db.FloatFromNumeric(u.ConversionQty),
		Barcode:         barcode,
		RetailPrice:     u.RetailPrice,
		WholesaleMinQty: wsMin,
		WholesalePrice:  wsPrice,
	}
}

// isManagementRole reports whether the role may see HPP/cost fields.
func isManagementRole(role string) bool {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case "OWNER", "MANAGER":
		return true
	}
	return false
}

// fingerprintUnixNano safely converts the catalog fingerprint timestamp column to Unix
// nanoseconds regardless of how sqlc typed it (pgtype.Timestamptz, time.Time, pointer,
// or textual timestamps).
func fingerprintUnixNano(v any) int64 {
	t, ok := fingerprintTime(v)
	if !ok {
		return 0
	}
	return t.UnixNano()
}

// fingerprintTime resolves a fingerprint timestamp value to a time.Time, reporting
// whether the conversion succeeded.
func fingerprintTime(v any) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		return t, true
	case *time.Time:
		if t != nil {
			return *t, true
		}
	case string:
		return parseFingerprintTime(t)
	case []byte:
		return parseFingerprintTime(string(t))
	}
	return fingerprintPGTime(v)
}

// fingerprintPGTime handles the pgtype timestamp variants of fingerprintTime.
func fingerprintPGTime(v any) (time.Time, bool) {
	switch t := v.(type) {
	case pgtype.Timestamptz:
		if t.Valid {
			return t.Time, true
		}
	case *pgtype.Timestamptz:
		if t != nil && t.Valid {
			return t.Time, true
		}
	case pgtype.Date:
		if t.Valid {
			return t.Time, true
		}
	}
	return time.Time{}, false
}

// parseFingerprintTime parses an RFC3339 timestamp string into a time.Time.
func parseFingerprintTime(s string) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

func toPublicBatch(b sqlc.ProductBatch) BatchPublicView {
	exp := ""
	if b.ExpiryDate.Valid {
		exp = b.ExpiryDate.Time.Format("2006-01-02")
	}
	var sell *int64
	if b.CustomSellPrice.Valid {
		v := b.CustomSellPrice.Int64
		sell = &v
	}
	return BatchPublicView{
		Code:         b.BatchCode,
		ExpiryDate:   exp,
		RemainingQty: db.FloatFromNumeric(b.RemainingQty),
		SellPrice:    sell,
		Notes:        b.Notes,
		ReceivedAt:   b.ReceivedAt.Time.UTC().Format(time.RFC3339),
	}
}

func validateUnits(units []UnitPayload) (string, []UnitPayload, error) {
	if len(units) == 0 {
		return "", nil, errors.New("minimal harus ada 1 satuan jual")
	}
	seen := make(map[string]struct{}, len(units))
	cleaned := make([]UnitPayload, 0, len(units))
	baseUnit := ""
	for _, u := range units {
		name := strings.ToUpper(strings.TrimSpace(u.Unit))
		if name == "" || u.Conversion <= 0 || u.RetailPrice < 0 {
			return "", nil, errors.New("nama satuan, konversi > 0, dan harga jual valid wajib diisi")
		}
		if _, dup := seen[name]; dup {
			return "", nil, fmt.Errorf("satuan %s duplikat", name)
		}
		seen[name] = struct{}{}
		u.Unit = name
		cleaned = append(cleaned, u)
		if math.Abs(u.Conversion-1.0) < 0.0001 && baseUnit == "" {
			baseUnit = name
		}
	}
	if baseUnit == "" {
		baseUnit = cleaned[0].Unit
	}
	return baseUnit, cleaned, nil
}

func syncUnits(ctx context.Context, q *sqlc.Queries, tenantID, productID pgtype.UUID, units []UnitPayload) error {
	names := make([]string, 0, len(units))
	for _, u := range units {
		names = append(names, u.Unit)
		var bar pgtype.Text
		if u.Barcode != nil && strings.TrimSpace(*u.Barcode) != "" {
			bar = pgtype.Text{String: strings.TrimSpace(*u.Barcode), Valid: true}
		}
		var wsMin pgtype.Numeric
		if u.WholesaleMinQty != nil && *u.WholesaleMinQty > 0 {
			wsMin = db.NumericFromFloat(*u.WholesaleMinQty, 3)
		}
		var wsPrice pgtype.Int8
		if u.WholesalePrice != nil && *u.WholesalePrice >= 0 {
			wsPrice = pgtype.Int8{Int64: *u.WholesalePrice, Valid: true}
		}
		if _, err := q.UpsertProductUnit(ctx, sqlc.UpsertProductUnitParams{
			TenantID:        tenantID,
			ProductID:       productID,
			UnitName:        u.Unit,
			ConversionQty:   db.NumericFromFloat(u.Conversion, 3),
			Barcode:         bar,
			RetailPrice:     u.RetailPrice,
			WholesaleMinQty: wsMin,
			WholesalePrice:  wsPrice,
		}); err != nil {
			return fmt.Errorf("upsert unit %s: %w", u.Unit, err)
		}
	}
	if err := q.DeleteRemovedProductUnits(ctx, sqlc.DeleteRemovedProductUnitsParams{
		TenantID:  tenantID,
		ProductID: productID,
		Column3:   names,
	}); err != nil {
		return fmt.Errorf("delete removed units: %w", err)
	}
	return nil
}

func replaceBatches(ctx context.Context, q *sqlc.Queries, tenantID, productID pgtype.UUID, defaultCost float64, batches []BatchInput, mode strangleMode) error {
	for idx, b := range batches {
		expDate, err := parseExpiryForMode(b.ExpiryDate, mode)
		if err != nil {
			return err
		}
		params := batchUpsertParams(tenantID, productID, defaultCost, idx, b, mode, expDate)
		if _, err := q.UpsertProductBatch(ctx, params); err != nil {
			return fmt.Errorf("upsert batch %s: %w", params.BatchCode, err)
		}
	}
	return nil
}

// batchUpsertParams merakit parameter upsert satu batch: kode default, HPP
// fallback & pembulatan mode enforce, harga jual kustom, serta waktu terima.
func batchUpsertParams(tenantID, productID pgtype.UUID, defaultCost float64, idx int, b BatchInput, mode strangleMode, expDate pgtype.Date) sqlc.UpsertProductBatchParams {
	code := strings.TrimSpace(b.Code)
	if code == "" {
		code = fmt.Sprintf("B-%04d-%d", time.Now().UnixMilli()%10000, idx+1)
	}
	uCost := b.UnitCost
	if uCost <= 0 {
		uCost = defaultCost
	}
	if mode.enforcing() {
		uCost = roundCost4(uCost)
	}
	var customSell pgtype.Int8
	if b.SellPrice != nil && *b.SellPrice > 0 {
		customSell = pgtype.Int8{Int64: *b.SellPrice, Valid: true}
	}
	recAt := time.Now().UTC()
	if b.ReceivedAt != "" {
		if parsed, err := time.Parse(time.RFC3339, b.ReceivedAt); err == nil {
			recAt = parsed
		}
	}
	qty := math.Max(0, roundQty3(b.RemainingQty))
	return sqlc.UpsertProductBatchParams{
		TenantID:        tenantID,
		ProductID:       productID,
		BatchCode:       code,
		ExpiryDate:      expDate,
		InitialQty:      db.NumericFromFloat(qty, 3),
		RemainingQty:    db.NumericFromFloat(qty, 3),
		UnitCost:        db.NumericFromFloat(uCost, 4),
		CustomSellPrice: customSell,
		Notes:           strings.TrimSpace(b.Notes),
		ReceivedAt:      pgtype.Timestamptz{Time: recAt, Valid: true},
	}
}

func parseNullableDate(s string) (pgtype.Date, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return pgtype.Date{Valid: false}, nil
	}
	t, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return pgtype.Date{}, fmt.Errorf("format tanggal EXP harus YYYY-MM-DD (%q)", trimmed)
	}
	return pgtype.Date{Time: t, Valid: true}, nil
}

func generateSKU(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToUpper(name) {
		switch {
		case (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		case !lastDash && b.Len() > 0:
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 10 {
			break
		}
	}
	prefix := strings.Trim(b.String(), "-")
	if prefix == "" {
		prefix = "BRG"
	}
	suf := make([]byte, 2)
	_, _ = rand.Read(suf)
	return prefix + "-" + strings.ToUpper(hex.EncodeToString(suf))
}

func roundQty3(v float64) float64 {
	return math.Round(v*1000) / 1000
}

func isUniqueErr(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// --- Tahap 2 (#3): normalisasi & validasi katalog (shadow & enforce) ---
//
// CATALOG_STRANGLE_MODE=shadow membuat CreateProduct, UpdateProduct, dan StockIn
// memeriksa payload dengan helper normalize.go lalu mencatat temuan sebagai
// warning slog. Tidak ada nilai yang diubah dan tidak ada request yang ditolak,
// sehingga data iPOS yang masuk bertahap tetap diproses persis seperti
// sebelumnya (zero-domino) dan kontrak JSON tidak bertambah field.
//
// CATALOG_STRANGLE_MODE=enforce mencatat temuan yang sama, lalu merapikan
// payload ke bentuk kanonik kolom basis data (nama/alias, SKU & barcode, HPP 4
// desimal, tanggal EXP longgar iPOS) dan hanya menolak data yang tidak dapat
// dirapikan secara deterministik (satuan jual tak dikenal saat stok masuk).
// Nama barang kembar tetap dilaporkan sebagai warning, tidak diblokir, agar
// impor bertahap iPOS tidak terhenti sebelum owner meninjau katalognya.

// reportShadowFindings mencetak temuan shadow sebagai warning; tanpa temuan
// tidak ada log yang ditulis sama sekali.
func (s *Service) reportShadowFindings(action string, findings []string) {
	for _, f := range findings {
		slog.Warn("catalog shadow: " + action + ": " + f)
	}
}

// productFindings membandingkan payload produk dengan hasil normalisasi baku
// tanpa menyentuh payload. excludeID diabaikan saat memeriksa duplikat nama
// (dipakai UpdateProduct supaya produk tidak dianggap duplikat dirinya).
func (s *Service) productFindings(ctx context.Context, tenantID, excludeID pgtype.UUID, in SaveProductInput, mode strangleMode) []string {
	findings := make([]string, 0, 4)
	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	productScalarFindings(in, add)
	productUnitFindings(in.Units, add)
	productBatchFindings(in.Batches, mode, add)
	s.checkProductDuplicateName(ctx, tenantID, excludeID, in.Name, add)
	return findings
}

// findingAdder appends one formatted finding to the caller's accumulator.
type findingAdder func(format string, args ...any)

// productScalarFindings reports normalization drift on the product's scalar fields.
func productScalarFindings(in SaveProductInput, add findingAdder) {
	if norm := normalizeName(in.Name); norm != strings.TrimSpace(in.Name) {
		add("name %q perlu normalisasi whitespace menjadi %q", in.Name, norm)
	}
	if skuNorm := strings.ToUpper(normalizeBarcode(in.SKU)); skuNorm != strings.TrimSpace(in.SKU) {
		add("sku %q akan disimpan dalam bentuk kanonik %q (spasi/tanda hubung dibuang, huruf besar)", in.SKU, skuNorm)
	}
	if norm := normalizeName(in.Alias); norm != strings.TrimSpace(in.Alias) {
		add("alias %q perlu normalisasi whitespace menjadi %q", in.Alias, norm)
	}
	if in.CostPrice < 0 {
		add("cost_price %v negatif akan di-clamp menjadi 0", in.CostPrice)
	} else if roundCost4(in.CostPrice) != in.CostPrice {
		add("cost_price %v perlu pembulatan 4 desimal menjadi %v", in.CostPrice, roundCost4(in.CostPrice))
	}
	if in.Stock < 0 || in.MinStock < 0 {
		add("stok/min_stok negatif akan di-clamp menjadi 0")
	}
}

// productUnitFindings reports wholesale-price and barcode drift across units.
func productUnitFindings(units []UnitPayload, add findingAdder) {
	seenBarcode := make(map[string]string, len(units))
	for _, u := range units {
		unitLabel := strings.ToUpper(strings.TrimSpace(u.Unit))
		productUnitWholesaleFinding(u, unitLabel, add)
		productUnitBarcodeFinding(u, unitLabel, seenBarcode, add)
	}
}

// productUnitWholesaleFinding reports an ignored negative or non-discounted wholesale price.
func productUnitWholesaleFinding(u UnitPayload, unitLabel string, add findingAdder) {
	if u.WholesalePrice == nil {
		return
	}
	switch {
	case *u.WholesalePrice < 0:
		add("harga grosir satuan %s %d negatif akan diabaikan", unitLabel, *u.WholesalePrice)
	case u.RetailPrice > 0 && *u.WholesalePrice >= u.RetailPrice:
		add("harga grosir satuan %s (Rp %d) tidak lebih murah dari harga jual (Rp %d)",
			unitLabel, *u.WholesalePrice, u.RetailPrice)
	}
}

// productUnitBarcodeFinding reports duplicate or non-canonical unit barcodes.
func productUnitBarcodeFinding(u UnitPayload, unitLabel string, seenBarcode map[string]string, add findingAdder) {
	if u.Barcode == nil {
		return
	}
	raw := strings.TrimSpace(*u.Barcode)
	if raw == "" {
		return
	}
	key := normalizeBarcode(raw)
	if prev, dup := seenBarcode[key]; dup {
		add("barcode %q pada satuan %s sama dengan satuan %s; index unik per tenant akan menolaknya",
			raw, unitLabel, prev)
	} else {
		seenBarcode[key] = unitLabel
	}
	if key != raw {
		add("barcode satuan %s %q mengandung spasi/tanda hubung; index unik memakai %q",
			unitLabel, *u.Barcode, key)
	}
}

// productBatchExpiryFinding reports malformed or non-ISO batch expiry dates.
func productBatchExpiryFinding(b BatchInput, label string, mode strangleMode, add findingAdder) {
	if exp := strings.TrimSpace(b.ExpiryDate); exp != "" {
		if _, err := parseFlexibleDate(b.ExpiryDate); err != nil {
			add("%s %v", label, err)
		} else if _, err := parseNullableDate(b.ExpiryDate); err != nil {
			if mode.enforcing() {
				add("%s expiry_date %q format non-ISO (DD/MM/YYYY) akan dikonversi otomatis", label, b.ExpiryDate)
			} else {
				add("%s expiry_date %q memakai format non-ISO (DD/MM/YYYY); saat ini ditolak", label, b.ExpiryDate)
			}
		}
	}
}

// productBatchFindings reports batch code, expiry, cost, and remaining-qty drift.
func productBatchFindings(batches []BatchInput, mode strangleMode, add findingAdder) {
	seenBatchCode := make(map[string]int, len(batches))
	for i, b := range batches {
		label := fmt.Sprintf("batch ke-%d", i+1)
		if code := strings.TrimSpace(b.Code); code != "" {
			if normalizeName(code) != code {
				add("%s code %q perlu normalisasi whitespace menjadi %q", label, b.Code, normalizeName(code))
			}
			if prev, dup := seenBatchCode[code]; dup {
				add("%s code %q duplikat dengan batch ke-%d pada payload yang sama", label, code, prev)
			} else {
				seenBatchCode[code] = i + 1
			}
		}
		productBatchExpiryFinding(b, label, mode, add)
		if roundCost4(b.UnitCost) != b.UnitCost {
			add("%s unit_cost %v perlu pembulatan 4 desimal menjadi %v", label, b.UnitCost, roundCost4(b.UnitCost))
		}
		if b.RemainingQty < 0 {
			add("%s remaining_qty negatif akan di-clamp menjadi 0", label)
		}
	}
}

// checkProductDuplicateName reports the first same-name product in the tenant, ignoring excludeID.
func (s *Service) checkProductDuplicateName(ctx context.Context, tenantID, excludeID pgtype.UUID, name string, add findingAdder) {
	key := productNameKey(name)
	if key == "" {
		return
	}
	prods, err := s.queries.ListProductsByTenant(ctx, tenantID)
	if err != nil {
		add("pemeriksaan duplikat nama gagal: %v", err)
	}
	for _, p := range prods {
		if excludeID.Valid && p.ID == excludeID {
			continue
		}
		if productNameKey(p.Name) == key {
			add("nama barang sama dengan produk %q (SKU %s)", p.Name, p.Sku)
			break
		}
	}
}

// stockInFindings memeriksa drift normalisasi pada payload stok masuk tanpa
// mengubah nilai yang diproses.
func stockInFindings(in StockInInput, mode strangleMode) []string {
	findings := make([]string, 0, 2)
	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	if norm := normalizeName(in.UnitName); norm != strings.TrimSpace(in.UnitName) {
		add("unit_name %q perlu normalisasi whitespace menjadi %q", in.UnitName, norm)
	}
	if in.UnitBuyPrice < 0 {
		add("unit_buy_price %d negatif akan diabaikan (HPP lama dipertahankan)", in.UnitBuyPrice)
	}
	if in.SellPrice < 0 {
		add("sell_price %d negatif akan diabaikan", in.SellPrice)
	}
	if roundQty3(in.Qty) != in.Qty {
		add("qty %v akan dibulatkan menjadi %.3f", in.Qty, roundQty3(in.Qty))
	}
	if exp := strings.TrimSpace(in.ExpiryDate); exp != "" {
		if _, err := parseFlexibleDate(in.ExpiryDate); err != nil {
			add("%v", err)
		} else if _, err := parseNullableDate(in.ExpiryDate); err != nil {
			if mode.enforcing() {
				add("expiry_date %q format non-ISO (DD/MM/YYYY) akan dikonversi otomatis", in.ExpiryDate)
			} else {
				add("expiry_date %q memakai format non-ISO (DD/MM/YYYY); saat ini ditolak", in.ExpiryDate)
			}
		}
	}
	return findings
}
