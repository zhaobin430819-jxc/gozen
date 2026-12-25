package openapi

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDocument(t *testing.T) {
	type Body struct {
		Name string `json:"name" validate:"required,max=10"`
	}
	d := New()
	r := gin.New()
	d.Handle(r.Group("/v2"), "POST", "/users", func(*gin.Context) {}, Operation{Group: "用户", Summary: "新增", JSON: Body{}, Response: Body{}})
	d.Mount(r, "test")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/openapi.json", nil))
	if !json.Valid(w.Body.Bytes()) {
		t.Fatal(w.Body)
	}
	for _, item := range []string{`"maxLength":10`, `"required":["name"]`, `"/v2/users"`, `"application/json"`, `"timestamp"`} {
		if !strings.Contains(w.Body.String(), item) {
			t.Fatal(item, w.Body)
		}
	}
}
