package router

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/infra/clock"
	"gozen.com/framework/internal/pkg/httpkit"
	"gozen.com/framework/internal/pkg/openapi"
	"gozen.com/framework/internal/pkg/response"
	"gozen.com/framework/internal/pkg/validator"
)

func TestBookings(t *testing.T) {
	v, err := validator.New()
	if err != nil {
		t.Fatal(err)
	}
	h := httpkit.NewHandler(response.New(clock.New(), slog.New(slog.DiscardHandler)), v, func(context.Context) error { return nil })
	h.Docs = openapi.New()
	r := gin.New()
	RegisterBookings(r.Group("/v1"), h)
	h.Docs.Mount(r, "booking_bff")
	call := func(method, path, body string, status, code int) booking {
		t.Helper()
		req := httptest.NewRequest(method, "/v1/bookings"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var got struct {
			Code int
			Data booking
		}
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Code != code {
			t.Fatal(w.Code, w.Body)
		}
		return got.Data
	}
	call("POST", "", "{}", 400, 40000)
	call("POST", "", `{"seat":9}`, 400, 40000)
	call("GET", "/invalid", "", 400, 40000)
	const body = `{"seat":3}`
	first := call("POST", "", body, 200, 0)
	if first.ID == "" || first.Seat != 3 {
		t.Fatal(first)
	}
	call("POST", "", body, 409, 40901)
	path := "/" + first.ID
	for _, method := range []string{"GET", "DELETE"} {
		if got := call(method, path, "", 200, 0); got != first {
			t.Fatal(got)
		}
	}
	call("GET", path, "", 404, 40403)
	second := call("POST", "", body, 200, 0)
	call("DELETE", path, "", 404, 40403)
	if got := call("GET", "/"+second.ID, "", 200, 0); got != second {
		t.Fatal(got)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/openapi.json", nil))
	var doc struct{ Paths map[string]map[string]any }
	if json.Unmarshal(w.Body.Bytes(), &doc) != nil || doc.Paths["/v1/bookings"]["post"] == nil || doc.Paths["/v1/bookings/{id}"]["get"] == nil || doc.Paths["/v1/bookings/{id}"]["delete"] == nil {
		t.Fatal(w.Body)
	}
}

func TestConcurrentReservations(t *testing.T) {
	s := &reservations{byID: make(map[string]booking)}
	results := make(chan bool, 32)
	for range cap(results) {
		go func() { _, err := s.reserve(1); results <- err == nil }()
	}
	wins := 0
	for range cap(results) {
		if <-results {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("同座预约成功 %d 次", wins)
	}
}
