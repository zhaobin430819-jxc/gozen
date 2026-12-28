package bff_test

import (
	"encoding/json"
	"maps"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	approuter "gozen.com/framework/internal/bff/app_bff/router"
	webrouter "gozen.com/framework/internal/bff/web_bff/router"
	"gozen.com/framework/internal/bootstrap"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/openapi"
)

// 边界值使用指针，区分未声明与显式限制为零。
type contractSchema struct {
	Type, Format                string
	Enum, Required              []string
	MinLength, MaxLength        *int
	Minimum, Maximum            *json.Number
	MinItems, MaxItems          *int
	Nullable                    bool
	Items, AdditionalProperties *contractSchema
	Properties                  map[string]contractSchema
}
type parameter struct {
	Name, In string
	Required bool
	Schema   contractSchema
}
type media map[string]struct{ Schema contractSchema }
type requestBody struct {
	Required bool
	Content  media
}

type operation struct {
	Parameters  []parameter
	RequestBody *requestBody
	Responses   map[string]struct {
		Description string
		Content     media
	}
}

func businessRoutes(engine *gin.Engine) map[string]bool {
	routes := map[string]bool{}
	for _, r := range engine.Routes() {
		if r.Path == "/healthz" || r.Path == "/readyz" {
			continue
		}
		parts := strings.Split(r.Path, "/")
		for i, part := range parts {
			if name, ok := strings.CutPrefix(part, ":"); ok {
				parts[i] = "{" + name + "}"
			}
		}
		routes[r.Method+" "+strings.Join(parts, "/")] = true
	}
	return routes
}

// 用独立基线同时核对 Gin 路由和公开文档，避免两者同步改错时漏报。
func TestOpenAPIContract(t *testing.T) {
	name := contractSchema{Type: "string", MaxLength: new(64)}
	lang := contractSchema{Type: "string", Enum: []string{"zh", "en"}}
	form := contractSchema{Type: "object", Required: []string{"name"}, Properties: map[string]contractSchema{"name": name}}
	body := contractSchema{Type: "object", Properties: map[string]contractSchema{"name": name, "lang": lang}}
	type request struct {
		params []parameter
		body   *requestBody
	}
	for _, tc := range []struct {
		name      string
		newRouter routerFactory
		want      map[string]request
		fields    []string
	}{
		{"web_bff", webrouter.New, map[string]request{
			"GET /api/web/v1/hello": {params: []parameter{{"lang", "query", false, lang}, {"name", "query", false, name}}},
			"POST /api/web/v1/hello/{lang}": {params: []parameter{{"lang", "path", true, lang}}, body: &requestBody{true, media{
				"application/x-www-form-urlencoded": {form}, "multipart/form-data": {form}}}},
		}, []string{"lang", "message", "name"}},
		{"app_bff", approuter.New, map[string]request{
			"POST /api/app/v1/hello": {body: &requestBody{true, media{"application/json": {body}}}},
		}, []string{"message"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := strings.ToUpper(tc.name)
			t.Setenv(env+"_SERVER_PREFIX", "")
			t.Setenv(env+"_MYSQL_ENABLED", "false")
			t.Setenv(env+"_REDIS_ENABLED", "false")
			cfg, err := config.Load(tc.name, config.Options{File: filepath.Join("..", "..", "configs", tc.name, "prod.yaml")})
			if err != nil {
				t.Fatal(err)
			}
			plain := helloRouter(t, tc.newRouter, cfg.Server.Prefix)
			routes := businessRoutes(plain)
			r := helloRouter(t, func(deps *bootstrap.Dependencies) *gin.Engine {
				deps.HTTP.Docs = openapi.New()
				engine := tc.newRouter(deps)
				if !maps.Equal(routes, businessRoutes(engine)) {
					t.Fatal("文档开关改变了业务路由")
				}
				deps.HTTP.Docs.Mount(engine, tc.name)
				return engine
			}, cfg.Server.Prefix)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", "/openapi.json", nil))
			var spec struct {
				Paths map[string]map[string]operation
			}
			if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil || w.Code != 200 {
				t.Fatal(w.Code, err)
			}
			ops := map[string]operation{}
			for path, methods := range spec.Paths {
				for method, op := range methods {
					ops[strings.ToUpper(method)+" "+path] = op
				}
			}
			if len(routes) != len(tc.want) || len(ops) != len(tc.want) {
				t.Fatalf("基线 %v，路由 %v，文档 %v", slices.Sorted(maps.Keys(tc.want)), routes, slices.Sorted(maps.Keys(ops)))
			}
			for key, want := range tc.want {
				op, ok := ops[key]
				if !ok || !routes[key] {
					t.Errorf("%s 缺失，路由 %v，文档 %v", key, routes[key], ok)
					continue
				}
				if !reflect.DeepEqual(op.Parameters, want.params) {
					t.Errorf("%s 参数变化 %+v", key, op.Parameters)
				}
				if !reflect.DeepEqual(op.RequestBody, want.body) {
					t.Errorf("%s 请求体变化 %+v", key, op.RequestBody)
				}
				checkResponses(t, key, op, tc.fields)
			}
		})
	}
}

func checkResponses(t *testing.T, key string, op operation, fields []string) {
	t.Helper()
	data := contractSchema{Type: "object", Properties: map[string]contractSchema{}}
	for _, field := range fields {
		data.Properties[field] = contractSchema{Type: "string"}
	}
	checkBody := func(status string, want contractSchema) {
		t.Helper()
		expected := contractSchema{Type: "object", Properties: map[string]contractSchema{
			"code": {Type: "integer"}, "msg": {Type: "string"}, "timestamp": {Type: "integer", Format: "int64"}, "data": want,
		}}
		if got := op.Responses[status].Content["application/json"].Schema; !reflect.DeepEqual(got, expected) {
			t.Errorf("%s 状态 %s 响应约束变化 %+v", key, status, got)
		}
	}
	checkBody("200", data)
	codes := map[string]string{"400": "40000", "404": "40401", "413": "41300", "500": "50000", "504": "50400"}
	if len(op.Responses) != len(codes)+1 {
		t.Errorf("%s 状态码变化 %v", key, slices.Sorted(maps.Keys(op.Responses)))
	}
	for status, code := range codes {
		resp := op.Responses[status]
		checkBody(status, contractSchema{Type: "object", Nullable: true})
		if !strings.HasSuffix(resp.Description, "（"+code+"）") {
			t.Errorf("%s 状态 %s 应声明业务码 %s，得到 %s", key, status, code, resp.Description)
		}
	}
}

// 用真实 DTO 经文档生成和解码两步，避免仅测试静态 JSON 而漏掉标签转换错误。
func TestOpenAPIBounds(t *testing.T) {
	type item struct {
		Name string `json:"name" validate:"omitempty,min=2,max=64"`
	}
	type payload struct {
		Items []item  `json:"items" validate:"min=0,max=3"`
		Index int     `json:"index" validate:"min=0,max=20"`
		Price float64 `json:"price" validate:"min=-1.5,max=5.75"`
	}
	doc := openapi.New()
	r := gin.New()
	doc.Handle(r.Group("/test"), "POST", "/limits", func(*gin.Context) {}, openapi.Operation{JSON: payload{}, Response: payload{}})
	doc.Mount(r, "test")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/openapi.json", nil))
	var spec struct {
		Paths map[string]map[string]operation
	}
	if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	op := spec.Paths["/test/limits"]["post"]
	if op.RequestBody == nil {
		t.Fatal("缺少请求体")
	}
	want := contractSchema{Type: "object", Properties: map[string]contractSchema{
		"items": {Type: "array", MinItems: new(0), MaxItems: new(3), Items: &contractSchema{Type: "object", Properties: map[string]contractSchema{
			"name": {Type: "string", MinLength: new(2), MaxLength: new(64)},
		}}},
		"index": {Type: "integer", Minimum: new(json.Number("0")), Maximum: new(json.Number("20"))},
		"price": {Type: "number", Minimum: new(json.Number("-1.5")), Maximum: new(json.Number("5.75"))},
	}}
	for _, got := range []contractSchema{op.RequestBody.Content["application/json"].Schema, op.Responses["200"].Content["application/json"].Schema.Properties["data"]} {
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("未保留嵌套字段边界 %+v", got)
		}
		name := got.Properties["items"].Items.Properties["name"]
		if reflect.DeepEqual(name, contractSchema{Type: "string", MaxLength: new(64)}) {
			t.Fatal("未能检测新增的最小姓名长度")
		}
	}
}
