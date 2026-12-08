package finance

import (
	"net/http"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/hst"
)

func (c *call) hst() *hst.Service { return hst.NewService(c.tx) }

func listHSTWorkpapers(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	list, err := c.hst().List(r.Context(), c.schema, c.tenantID, c.userID)
	return http.StatusOK, list, err
}

func getHSTWorkpaper(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "workpaperID")
	if err != nil {
		return 0, nil, err
	}
	wp, err := c.hst().Get(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, wp, err
}

func prepareHSTWorkpaper(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var req hst.Request
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	wp, err := c.hst().Prepare(r.Context(), c.schema, c.tenantID, c.userID, req)
	return http.StatusCreated, wp, err
}

func approveHSTWorkpaper(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "workpaperID")
	if err != nil {
		return 0, nil, err
	}
	var req hst.ApproveRequest
	if err = decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	wp, err := c.hst().Approve(r.Context(), c.schema, c.tenantID, c.userID, id, req.Note)
	return http.StatusOK, wp, err
}

func exportHSTWorkpaper(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "workpaperID")
	if err != nil {
		return 0, nil, err
	}
	wp, err := c.hst().Get(r.Context(), c.schema, c.tenantID, c.userID, id)
	if err != nil {
		return 0, nil, err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="hst_workpaper.csv"`)
	w.WriteHeader(http.StatusOK)
	_ = wp.CSV(w)
	return 0, nil, nil // response already written
}
