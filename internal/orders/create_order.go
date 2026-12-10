package orders

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/auth"
	"github.com/Ahmad-Saif-Almuflihin-4342301053/serambi-pos/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CreateOrder executes atomic server-side pricing, FEFO locking/deduction,
// hybrid approval, and idempotency handling.
func (s *Service) CreateOrder(ctx context.Context, p auth.Principal, idempotencyKey string, in CreateOrderInput) (CreateOrderResponse, error) {
	idem := strings.TrimSpace(idempotencyKey)
	if idem == "" {
		return CreateOrderResponse{}, ErrIdempotencyRequired
	}
	isMgmt := isManagementRole(p.Role)
	if err := validateCreateOrderRequest(isMgmt, in); err != nil {
		return CreateOrderResponse{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CreateOrderResponse{}, fmt.Errorf("begin create order tx: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	existing, err := lookupIdempotentOrder(ctx, q, p.TenantID, idem)
	if err != nil {
		return CreateOrderResponse{}, err
	}
	if existing != nil {
		view, err := s.buildOrderView(ctx, q, p.TenantID, p.Role, *existing)
		if err != nil {
			return CreateOrderResponse{}, err
		}
		return CreateOrderResponse{Order: view, Replayed: true}, nil
	}

	settings, err := q.GetAppSettingsByTenantID(ctx, p.TenantID)
	if err != nil {
		return CreateOrderResponse{}, fmt.Errorf("load app settings: %w", err)
	}

	payState, err := resolvePaymentOutcome(p.Role, in, settings)
	if err != nil {
		return CreateOrderResponse{}, err
	}

	custID, custRow, customPrices, err := loadCustomerContext(ctx, q, p.TenantID, in.CustomerID)
	if err != nil {
		return CreateOrderResponse{}, err
	}

	lockedProds, unitsMap, err := lockAndLoadProducts(ctx, q, p.TenantID, in.Items)
	if err != nil {
		return CreateOrderResponse{}, err
	}

	computed, grandTotal, totalHPP, err := priceAndDeductItems(priceAndDeductParams{
		ctx:          ctx,
		q:            q,
		p:            p,
		settings:     settings,
		items:        in.Items,
		locked:       lockedProds,
		unitsMap:     unitsMap,
		cust:         custRow,
		customPrices: customPrices,
		deductStock:  payState.finalStatus != "PENDING",
	})
	if err != nil {
		return CreateOrderResponse{}, err
	}

	if in.DiscountTotal > 0 && isMgmt {
		grandTotal = maxInt64(0, grandTotal-in.DiscountTotal)
	}
	applyCashApprovalLimit(isMgmt, &payState, grandTotal, settings)

	paidTotal, cashReceived, changeAmount, payMethodText, paymentStatus, err := finalizeMoneyFields(payState, grandTotal, in)
	if err != nil {
		return CreateOrderResponse{}, err
	}

	cashShiftID, err := attachCashShift(ctx, q, p, in, isMgmt, settings, payMethodText, paidTotal, paymentStatus)
	if err != nil {
		return CreateOrderResponse{}, err
	}

	seq, err := q.NextTenantCounter(ctx, sqlc.NextTenantCounterParams{
		TenantID:   p.TenantID,
		CounterKey: "order_number",
	})
	if err != nil {
		return CreateOrderResponse{}, fmt.Errorf("next order counter: %w", err)
	}
	orderNumber := fmt.Sprintf("SRB-%04d", seq)
	channel := resolveOrderChannel(in.Channel)

	var approvedBy pgtype.UUID
	if payState.finalStatus == "PAID" && isMgmt {
		approvedBy = p.UserID
	}

	ord, err := q.CreateOrder(ctx, sqlc.CreateOrderParams{
		TenantID:       p.TenantID,
		OrderNumber:    orderNumber,
		IdempotencyKey: idem,
		CustomerID:     custID,
		CustomerName:   custRow.Name,
		QueueLabel:     strings.TrimSpace(in.QueueLabel),
		Status:         payState.finalStatus,
		Channel:        channel,
		PaymentMethod:  payMethodText,
		GrandTotal:     grandTotal,
		PaidTotal:      paidTotal,
		TotalHpp:       totalHPP,
		CashReceived:   cashReceived,
		ChangeAmount:   changeAmount,
		CashShiftID:    cashShiftID,
		CreatedBy:      p.UserID,
		ApprovedBy:     approvedBy,
		OrderedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	if err != nil {
		return CreateOrderResponse{}, fmt.Errorf("insert order: %w", err)
	}

	if err := persistOrderItemsAndPayments(ctx, q, p, ord, computed, payMethodText, paidTotal, paymentStatus, cashShiftID, approvedBy); err != nil {
		return CreateOrderResponse{}, err
	}

	view, err := s.buildOrderView(ctx, q, p.TenantID, p.Role, ord)
	if err != nil {
		return CreateOrderResponse{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return CreateOrderResponse{}, fmt.Errorf("commit create order: %w", err)
	}

	return CreateOrderResponse{Order: view, Replayed: false}, nil
}

// validateCreateOrderRequest rejects empty carts and staff-side overrides
// before the transaction begins.
func validateCreateOrderRequest(isMgmt bool, in CreateOrderInput) error {
	if len(in.Items) == 0 {
		return fmt.Errorf("%w: keranjang kosong", ErrInvalidInput)
	}
	return rejectStaffOverrides(isMgmt, in)
}

// lookupIdempotentOrder returns a previously persisted order replayed by its
// idempotency key, or (nil, nil) when no such order exists yet.
func lookupIdempotentOrder(ctx context.Context, q *sqlc.Queries, tenantID pgtype.UUID, idem string) (*sqlc.Order, error) {
	existing, err := q.GetOrderByIdempotencyKey(ctx, sqlc.GetOrderByIdempotencyKeyParams{
		TenantID:       tenantID,
		IdempotencyKey: idem,
	})
	if err == nil {
		return &existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("check idempotency key: %w", err)
	}
	return nil, nil
}

// attachCashShift locks the tenant's open cash shift (if any) and records the
// expected cash for a confirmed cash payment; returns a zero UUID when no
// shift is available and the caller's role/config does not require one.
func attachCashShift(ctx context.Context, q *sqlc.Queries, p auth.Principal, in CreateOrderInput, isMgmt bool, settings sqlc.AppSetting, payMethodText pgtype.Text, paidTotal int64, paymentStatus string) (pgtype.UUID, error) {
	var cashShiftID pgtype.UUID
	if !(payMethodText.Valid && payMethodText.String == "CASH" && paidTotal > 0 && paymentStatus == "CONFIRMED") {
		return cashShiftID, nil
	}
	shift, err := q.LockOpenCashShiftByTenant(ctx, p.TenantID)
	if err == nil {
		cashShiftID = shift.ID
		if err := q.AddCashShiftExpectedCash(ctx, sqlc.AddCashShiftExpectedCashParams{
			ID:           shift.ID,
			TenantID:     p.TenantID,
			ExpectedCash: paidTotal,
		}); err != nil {
			return pgtype.UUID{}, fmt.Errorf("update shift expected cash: %w", err)
		}
		return cashShiftID, nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		if in.RequireOpenShift && !isMgmt && settings.FeatureBlindCashShift {
			return pgtype.UUID{}, ErrShiftNotOpen
		}
		return pgtype.UUID{}, nil
	}
	return pgtype.UUID{}, fmt.Errorf("lock open shift: %w", err)
}

// resolveOrderChannel normalises the channel flag from the request to the two
// supported values ("POS" or "WHATSAPP").
func resolveOrderChannel(channel string) string {
	if strings.EqualFold(strings.TrimSpace(channel), "WHATSAPP") {
		return "WHATSAPP"
	}
	return "POS"
}
