package finance

import (
	"net/http"
	"strings"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/assets"
)

func (c *call) assets() *assets.Service {
	return assets.NewService(c.tx, c.svc)
}

// --- categories ---

func listAssetCategories(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	list, err := c.assets().ListCategories(r.Context(), c.schema, c.tenantID)
	return http.StatusOK, list, err
}

func createAssetCategory(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var req assets.CreateCategoryRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	cat, err := c.assets().CreateCategory(r.Context(), c.schema, c.tenantID, &req)
	return http.StatusCreated, cat, err
}

func getAssetCategory(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "categoryID")
	if err != nil {
		return 0, nil, err
	}
	cat, err := c.assets().GetCategory(r.Context(), c.schema, c.tenantID, id)
	return http.StatusOK, cat, err
}

func deleteAssetCategory(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "categoryID")
	if err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, c.assets().DeleteCategory(r.Context(), c.schema, c.tenantID, id)
}

// --- assets ---

func listAssets(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	q := r.URL.Query()
	f := assets.AssetFilter{
		Status:     assets.AssetStatus(strings.ToUpper(q.Get("status"))),
		CategoryID: q.Get("category_id"),
		Search:     q.Get("search"),
	}
	list, err := c.assets().ListAssets(r.Context(), c.schema, c.tenantID, f)
	return http.StatusOK, list, err
}

func createAsset(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body struct {
		assets.CreateAssetRequest
		PurchaseDateStr string `json:"purchase_date"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.CreateAssetRequest
	req.UserID = c.userID
	if body.PurchaseDateStr != "" {
		d, err := parseDate("purchase_date", body.PurchaseDateStr)
		if err != nil {
			return 0, nil, err
		}
		if d != nil {
			req.PurchaseDate = *d
		}
	}
	a, err := c.assets().CreateAsset(r.Context(), c.schema, c.tenantID, &req)
	return http.StatusCreated, a, err
}

func getAsset(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "assetID")
	if err != nil {
		return 0, nil, err
	}
	a, err := c.assets().GetAsset(r.Context(), c.schema, c.tenantID, id)
	return http.StatusOK, a, err
}

func updateAsset(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "assetID")
	if err != nil {
		return 0, nil, err
	}
	var req assets.UpdateAssetRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	a, err := c.assets().UpdateAsset(r.Context(), c.schema, c.tenantID, id, &req)
	return http.StatusOK, a, err
}

func deleteAsset(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "assetID")
	if err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, c.assets().DeleteAsset(r.Context(), c.schema, c.tenantID, id)
}

func activateAsset(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "assetID")
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, map[string]string{"status": "ACTIVE"}, c.assets().ActivateAsset(r.Context(), c.schema, c.tenantID, id)
}

func disposeAsset(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "assetID")
	if err != nil {
		return 0, nil, err
	}
	var body struct {
		assets.DisposeAssetRequest
		DisposalDateStr string `json:"disposal_date"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.DisposeAssetRequest
	req.UserID = c.userID
	if body.DisposalDateStr != "" {
		d, err := parseDate("disposal_date", body.DisposalDateStr)
		if err != nil {
			return 0, nil, err
		}
		if d != nil {
			req.DisposalDate = *d
		}
	}
	return http.StatusOK, map[string]string{"status": "DISPOSED"}, c.assets().DisposeAsset(r.Context(), c.schema, c.tenantID, id, &req)
}

// --- depreciation ---

func recordDepreciation(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "assetID")
	if err != nil {
		return 0, nil, err
	}
	var body struct {
		PeriodStartStr string `json:"period_start"`
		PeriodEndStr   string `json:"period_end"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	ps, err := parseDate("period_start", body.PeriodStartStr)
	if err != nil || ps == nil {
		return 0, nil, badRequest("period_start is required (YYYY-MM-DD)")
	}
	pe, err := parseDate("period_end", body.PeriodEndStr)
	if err != nil || pe == nil {
		return 0, nil, badRequest("period_end is required (YYYY-MM-DD)")
	}
	req := &assets.RecordDepreciationRequest{
		PeriodStart: *ps,
		PeriodEnd:   *pe,
		UserID:      c.userID,
	}
	entry, err := c.assets().RecordDepreciation(r.Context(), c.schema, c.tenantID, id, req)
	return http.StatusCreated, entry, err
}

func getDepreciationHistory(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "assetID")
	if err != nil {
		return 0, nil, err
	}
	list, err := c.assets().GetDepreciationHistory(r.Context(), c.schema, c.tenantID, id)
	return http.StatusOK, list, err
}
