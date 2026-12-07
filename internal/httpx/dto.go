package httpx

import (
	"net/http"
	"strings"
)

// ProductPublicDTO is exposed to STAFF and strictly omits HPP/cost and profit fields at compile time.
type ProductPublicDTO struct {
	ID          string           `json:"id"`
	SKU         string           `json:"sku"`
	Alias       string           `json:"alias"`
	Name        string           `json:"name"`
	Rack        string           `json:"rack"`
	BaseUnit    string           `json:"base_unit"`
	Stock       float64          `json:"stock"`
	MinStock    float64          `json:"min_stock"`
	TrackExpiry bool             `json:"track_expiry"`
	IsActive    bool             `json:"is_active"`
	Units       []ProductUnitDTO `json:"units"`
}

// ProductUnitDTO represents a sellable packaging unit for a product.
type ProductUnitDTO struct {
	UnitName        string   `json:"unit"`
	ConversionQty   float64  `json:"conversion"`
	Barcode         string   `json:"barcode,omitempty"`
	RetailPrice     int64    `json:"retail_price"`
	WholesaleMinQty *float64 `json:"wholesale_min_qty,omitempty"`
	WholesalePrice  *int64   `json:"wholesale_price,omitempty"`
}

// ProductManagementDTO embeds ProductPublicDTO and adds HPP/profit fields exclusively for OWNER and MANAGER.
type ProductManagementDTO struct {
	ProductPublicDTO
	CostPrice   float64 `json:"cost_price"`
	TotalHPP    int64   `json:"total_hpp"`
	GrossProfit int64   `json:"gross_profit"`
}

// SerializeProductForRole returns a management DTO only for OWNER/MANAGER, and a redacted public DTO otherwise.
func SerializeProductForRole(role string, item ProductManagementDTO) any {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case "OWNER", "MANAGER":
		return item
	default:
		return item.ProductPublicDTO
	}
}

// HandleDemoCatalogItemProbe is a helper endpoint/check verifying role-based DTO projection.
func HandleProductDTOForRole(role string, sample ProductManagementDTO, w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, SerializeProductForRole(role, sample))
}
