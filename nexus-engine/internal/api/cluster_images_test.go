package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestClusterImagesEmptyWithoutCluster(t *testing.T) {
	r := adminRouter(t, adminTestConfig(t))
	w := doReq(t, r, http.MethodGet, "/api/v1/admin/cluster/images", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Images []string `json:"images"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Images) != 0 {
		t.Errorf("want no images without a cluster, got %+v", body.Images)
	}
}
