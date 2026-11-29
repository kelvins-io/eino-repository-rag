package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestHealthReportsInstance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("APP_INSTANCE", "app-1")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/health", nil)
	(&KnowledgeHandler{}).Health(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Code int `json:"code"`
		Data struct {
			Status   string `json:"status"`
			Instance string `json:"instance"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v body=%s", err, w.Body.String())
	}
	if body.Code != 0 || body.Data.Status != "up" || body.Data.Instance != "app-1" {
		t.Fatalf("body=%s", w.Body.String())
	}
}
