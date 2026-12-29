package openapi

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/config"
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

func TestExampleTypes(t *testing.T) {
	type input struct {
		Seat     int      `json:"seat" example:"3"`
		Large    uint64   `json:"large" example:"18446744073709551615"`
		Ratio    *float32 `json:"ratio" example:"1.25"`
		Active   bool     `json:"active" example:"false"`
		Name     string   `json:"name" example:"003"`
		Overflow int8     `json:"overflow" example:"128"`
		Negative uint     `json:"negative" example:"-1"`
		Invalid  float64  `json:"invalid" example:"NaN"`
		Flag     bool     `json:"flag" example:"maybe"`
	}
	props, _ := fields(reflect.TypeOf(input{}), "json", map[reflect.Type]bool{})
	for name, want := range map[string]string{"seat": "3", "large": "18446744073709551615", "ratio": "1.25", "active": "false", "name": `"003"`} {
		got, err := json.Marshal(props[name].(object)["example"])
		if err != nil || string(got) != want {
			t.Errorf("%s: %s %v", name, got, err)
		}
	}
	for _, name := range []string{"overflow", "negative", "invalid", "flag"} {
		if _, ok := props[name].(object)["example"]; ok {
			t.Errorf("不应生成无效示例 %s", name)
		}
	}
}

func TestSharedErrorStatus(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		d := New()
		api := gin.New().Group("/v1")
		api.Use(d.ConfigureAPI("", config.Session{}, config.RateLimit{}, config.Idempotency{Enabled: enabled}))
		d.Handle(api, "POST", "/bookings", func(*gin.Context) {}, Operation{Errors: map[int]string{400: "参数校验失败（40000）", 409: "座位已被预约（40901）"}})
		responses := d.paths["/v1/bookings"]["post"].(object)["responses"].(object)
		conflict := responses["409"].(object)["description"].(string)
		bad := responses["400"].(object)["description"].(string)
		if !strings.Contains(conflict, "40901") || strings.Contains(conflict, "40900") != enabled || strings.Count(bad, "40000") != 1 {
			t.Fatal(conflict, bad)
		}
	}
}
