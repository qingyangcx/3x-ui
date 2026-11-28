package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/locale"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// The trafficHistory route must default to a 24h 10-minute curve, honor an explicit
// ?range=, and reject an unrecognized one instead of silently falling back.
func TestClientGetTrafficHistoryHTTP(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	db := database.GetDB()
	if err := db.Create(&xray.ClientTraffic{Email: "history@example.com", Up: 100, Down: 200}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ClientTrafficBaseline{Email: "history@example.com", Up: 10, Down: 20}).Error; err != nil {
		t.Fatal(err)
	}
	bucket := (db.NowFunc().Unix() / 600) * 600
	if err := db.Create(&model.ClientTrafficSample{Email: "history@example.com", Resolution: 600, BucketStart: bucket, Up: 90, Down: 180}).Error; err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("I18n", func(_ locale.I18nType, key string, _ ...string) string { return key })
		c.Next()
	})
	NewClientController(router.Group("/panel/api/clients"))

	type point struct {
		T    int64 `json:"t"`
		Up   int64 `json:"up"`
		Down int64 `json:"down"`
	}
	type response struct {
		Success bool `json:"success"`
		Obj     struct {
			Points []point `json:"points"`
		} `json:"obj"`
	}
	get := func(t *testing.T, url string) (response, *httptest.ResponseRecorder) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, url, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", w.Code)
		}
		var resp response
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		return resp, w
	}
	sumOf := func(points []point) (up, down int64) {
		for _, p := range points {
			up += p.Up
			down += p.Down
		}
		return
	}

	t.Run("default range is 24h at 10-minute buckets, with the seeded delta at its own bucket", func(t *testing.T) {
		resp, _ := get(t, "/panel/api/clients/trafficHistory/history@example.com")
		if !resp.Success {
			t.Fatal("want success")
		}
		if len(resp.Obj.Points) != 144 {
			t.Fatalf("points = %d, want 144", len(resp.Obj.Points))
		}
		var found bool
		for _, p := range resp.Obj.Points {
			if p.T == bucket {
				found = true
				if p.Up != 90 || p.Down != 180 {
					t.Fatalf("seeded bucket = %+v, want 90/180", p)
				}
			}
		}
		if !found {
			t.Fatalf("seeded bucket %d missing from points", bucket)
		}
	})

	t.Run("explicit 7d range re-buckets the same delta into hourly points", func(t *testing.T) {
		resp, _ := get(t, "/panel/api/clients/trafficHistory/history@example.com?range=7d")
		if !resp.Success {
			t.Fatal("want success")
		}
		if len(resp.Obj.Points) != 168 {
			t.Fatalf("points = %d, want 168", len(resp.Obj.Points))
		}
		if up, down := sumOf(resp.Obj.Points); up != 90 || down != 180 {
			t.Fatalf("summed points = %d/%d, want 90/180", up, down)
		}
	})

	t.Run("unknown range is rejected", func(t *testing.T) {
		resp, w := get(t, "/panel/api/clients/trafficHistory/history@example.com?range=decade")
		if resp.Success {
			t.Fatalf("want failure, got success (body %s)", w.Body.String())
		}
	})
}
