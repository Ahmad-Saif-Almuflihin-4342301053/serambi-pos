package orders

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/auth"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/db"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/db/sqlc"
)

// priceAndDeductParams bundles the inputs of priceAndDeductItems so the
// per-item pricing/deduction logic can be split into small helpers without a
// long positional parameter list.
type priceAndDeductParams struct {
	ctx          context.Context
	q            *sqlc.Queries
	p            auth.Principal
	settings     sqlc.AppSetting
	items        []CreateOrderItemInput
	locked       map[string]sqlc.Product
	unitsMap     map[string][]sqlc.ProductUnit
	cust         sqlc.Customer
	customPrices map[string]int64
	deductStock  bool
}

// priceAndDeductItems walks the cart, resolves server-side pricing per line,
// and (when deductStock is true) locks/consumes FEFO stock under the caller's
// open transaction (FOR UPDATE already held).
func priceAndDeductItems(in priceAndDeductParams) ([]computedOrderItem, int64, int64, error) {
	computed := make([]computedOrderItem, 0, len(in.items))
	var grandTotal, totalHPP int64

	for _, it := range in.items {
		if it.Qty <= 0 {
			return nil, 0, 0, fmt.Errorf("%w: jumlah barang harus > 0", ErrInvalidInput)
		}
		qty := roundQty3(it.Qty)
		pidStr := strings.TrimSpace(it.ProductID)
		prod := in.locked[pidStr]

		unitObj, err := resolveSalesUnit(in.unitsMap[pidStr], it.Unit, prod.Name)
		if err != nil {
			return nil, 0, 0, err
		}

		conv := db.FloatFromNumeric(unitObj.ConversionQty)
		unitPrice, reason := resolveServerUnitPrice(*unitObj, prod.ID.String(), qty, in.cust, in.customPrices, it.ManualPriceOverride)
		lineTotal := int64(math.Round(qty * float64(unitPrice)))

		baseCost := db.FloatFromNumeric(prod.CostPrice)
		unitHPP := int64(math.Round(baseCost * conv))
		var allocs []allocatedBatch

		if in.deductStock {
			neededBase := roundQty3(qty * conv)
			if prod.TrackExpiry {
				allocs, unitHPP, err = in.deductExpiringStock(prod, it, neededBase, baseCost, conv, unitHPP)
				if err != nil {
					return nil, 0, 0, err
				}
			} else if err := in.deductSimpleStock(prod, neededBase, baseCost); err != nil {
				return nil, 0, 0, err
			}

			updated, err := in.updateProductStockAfterDeduct(prod, neededBase)
			if err != nil {
				return nil, 0, 0, err
			}
			prod = updated
			in.locked[pidStr] = prod
		}

		grandTotal += lineTotal
		totalHPP += int64(math.Round(qty * float64(unitHPP)))
		computed = append(computed, computedOrderItem{
			productID:   prod.ID,
			sku:         prod.Sku,
			name:        prod.Name,
			unitName:    unitObj.UnitName,
			conversion:  conv,
			qty:         qty,
			unitPrice:   unitPrice,
			priceReason: reason,
			unitHPP:     unitHPP,
			lineTotal:   lineTotal,
			batches:     allocs,
		})
	}

	return computed, grandTotal, totalHPP, nil
}

// resolveSalesUnit picks the requested selling unit, falling back to the first
// unit when the request does not match any of the product's units.
func resolveSalesUnit(units []sqlc.ProductUnit, requested, prodName string) (*sqlc.ProductUnit, error) {
	reqUnit := strings.ToUpper(strings.TrimSpace(requested))
	for i := range units {
		if strings.EqualFold(units[i].UnitName, reqUnit) {
			return &units[i], nil
		}
	}
	if len(units) > 0 {
		return &units[0], nil
	}
	return nil, fmt.Errorf("%w: barang %s tidak memiliki satuan jual", ErrInvalidInput, prodName)
}

// deductExpiringStock consumes sellable batches in FEFO order for an expiry-
// tracked product and recomputes the per-unit HPP from the actual batch costs.
func (in *priceAndDeductParams) deductExpiringStock(prod sqlc.Product, it CreateOrderItemInput, neededBase, baseCost, conv float64, unitHPP int64) ([]allocatedBatch, int64, error) {
	batches, err := in.q.LockSellableBatchesFEFO(in.ctx, sqlc.LockSellableBatchesFEFOParams{
		TenantID:  in.p.TenantID,
		ProductID: prod.ID,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("lock fefo batches: %w", err)
	}
	if pref := strings.TrimSpace(it.PreferredBatchCode); pref != "" {
		sort.SliceStable(batches, func(i, j int) bool {
			return strings.EqualFold(batches[i].BatchCode, pref) && !strings.EqualFold(batches[j].BatchCode, pref)
		})
	}

	remNeed := neededBase
	var lineCostSum float64
	var allocs []allocatedBatch
	for _, b := range batches {
		if remNeed <= 0.0001 {
			break
		}
		remBatch := db.FloatFromNumeric(b.RemainingQty)
		if remBatch <= 0 {
			continue
		}
		take := remNeed
		if remBatch < take {
			take = remBatch
		}
		take = roundQty3(take)
		nextBatchRem := roundQty3(remBatch - take)
		if _, err := in.q.UpdateProductBatchRemaining(in.ctx, sqlc.UpdateProductBatchRemainingParams{
			ID:           b.ID,
			TenantID:     in.p.TenantID,
			ProductID:    prod.ID,
			RemainingQty: db.NumericFromFloat(nextBatchRem, 3),
		}); err != nil {
			return nil, 0, fmt.Errorf("deduct batch %s: %w", b.BatchCode, err)
		}

		bCost := db.FloatFromNumeric(b.UnitCost)
		if bCost <= 0 {
			bCost = baseCost
		}
		_, _ = in.q.InsertStockMovement(in.ctx, sqlc.InsertStockMovementParams{
			TenantID:     in.p.TenantID,
			ProductID:    prod.ID,
			BatchID:      b.ID,
			MovementType: "SALE_OUT",
			QtyDelta:     db.NumericFromFloat(-take, 3),
			UnitCost:     db.NumericFromFloat(bCost, 4),
			Reason:       "Penjualan kasir",
			CreatedBy:    in.p.UserID,
		})
		allocs = append(allocs, allocatedBatch{
			batchID:   b.ID,
			batchCode: b.BatchCode,
			qtyBase:   take,
			unitCost:  bCost,
		})
		lineCostSum += take * bCost
		remNeed = roundQty3(remNeed - take)
	}

	if remNeed > 0.0001 && !in.settings.FeatureAllowNegativeStock {
		return nil, 0, fmt.Errorf("%w: stok %s tersisa %.2f %s", ErrInsufficientStock, prod.Name, db.FloatFromNumeric(prod.CurrentStock), prod.BaseUnit)
	}
	if neededBase > 0 && lineCostSum > 0 {
		unitHPP = int64(math.Round((lineCostSum / neededBase) * conv))
	}
	return allocs, unitHPP, nil
}

// deductSimpleStock consumes stock from a single base-unit pool for a product
// that is not expiry-tracked.
func (in *priceAndDeductParams) deductSimpleStock(prod sqlc.Product, neededBase, baseCost float64) error {
	curStock := db.FloatFromNumeric(prod.CurrentStock)
	if curStock < neededBase && !in.settings.FeatureAllowNegativeStock {
		return fmt.Errorf("%w: stok %s tersisa %.2f %s", ErrInsufficientStock, prod.Name, curStock, prod.BaseUnit)
	}
	_, _ = in.q.InsertStockMovement(in.ctx, sqlc.InsertStockMovementParams{
		TenantID:     in.p.TenantID,
		ProductID:    prod.ID,
		MovementType: "SALE_OUT",
		QtyDelta:     db.NumericFromFloat(-neededBase, 3),
		UnitCost:     db.NumericFromFloat(baseCost, 4),
		Reason:       "Penjualan kasir",
		CreatedBy:    in.p.UserID,
	})
	return nil
}

// updateProductStockAfterDeduct decrements the product's current stock and
// persists the new value; the returned product must be written back to the
// caller's locked map.
func (in *priceAndDeductParams) updateProductStockAfterDeduct(prod sqlc.Product, neededBase float64) (sqlc.Product, error) {
	nextStock := roundQty3(db.FloatFromNumeric(prod.CurrentStock) - neededBase)
	if !in.settings.FeatureAllowNegativeStock && nextStock < 0 {
		nextStock = 0
	}
	prod.CurrentStock = db.NumericFromFloat(nextStock, 3)
	if _, err := in.q.UpdateProductStockAndCost(in.ctx, sqlc.UpdateProductStockAndCostParams{
		ID:           prod.ID,
		TenantID:     in.p.TenantID,
		CurrentStock: prod.CurrentStock,
		CostPrice:    prod.CostPrice,
	}); err != nil {
		return prod, fmt.Errorf("update product stock: %w", err)
	}
	return prod, nil
}
