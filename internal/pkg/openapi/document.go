// openapi 包把注册路由时使用的 DTO 转换为 OpenAPI 3 文档。
package openapi

import (
	"maps"
	"net/http"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	files "github.com/swaggo/files/v2"
	"gozen.com/framework/internal/config"
)

type object = map[string]any
type Document struct {
	paths       map[string]object
	cookie      string
	session     config.Session
	limited     bool
	idempotency config.Idempotency
}

// ConfigureAPI 返回随业务中间件一起挂载的文档标记，Gin 子组会继承该标记。
func (d *Document) ConfigureAPI(cookie string, session config.Session, limit config.RateLimit, idem config.Idempotency) gin.HandlerFunc {
	d.cookie, d.session, d.limited, d.idempotency = cookie, session, limit.Enabled, idem
	return apiGroup
}

// 只在文档开启时加入这个具名函数。同前缀的公开组不会继承业务组的标记。
func apiGroup(*gin.Context) {}

func isAPI(group *gin.RouterGroup) bool {
	marker := reflect.ValueOf(apiGroup).Pointer()
	return slices.ContainsFunc(group.Handlers, func(handler gin.HandlerFunc) bool {
		return reflect.ValueOf(handler).Pointer() == marker
	})
}

type Operation struct {
	Group, Summary                    string
	Path, Query, JSON, Form, Response any
	Errors                            map[int]string
}

func New() *Document { return &Document{paths: map[string]object{}} }

// Handle 将文档与实际路由一起注册，关闭文档时不反射业务对象。
func (d *Document) Handle(api *gin.RouterGroup, method, route string, h gin.HandlerFunc, op Operation) {
	api.Handle(method, route, h)
	if d == nil {
		return
	}
	parts := strings.Split(path.Join(api.BasePath(), route), "/")
	for i, p := range parts {
		if strings.HasPrefix(p, ":") {
			parts[i] = "{" + p[1:] + "}"
		}
	}
	key := strings.Join(parts, "/")
	if d.paths[key] == nil {
		d.paths[key] = object{}
	}
	responses := object{"200": response("成功", schema(reflect.TypeOf(op.Response), map[reflect.Type]bool{}))}
	for status, description := range op.Errors {
		responses[strconv.Itoa(status)] = response(description, object{"nullable": true, "type": "object"})
	}
	spec := object{"summary": op.Summary, "tags": []string{op.Group}, "responses": responses}
	d.paths[key][strings.ToLower(method)] = spec
	var params []object
	for _, part := range []struct {
		in, tag string
		dto     any
	}{{"path", "uri", op.Path}, {"query", "form", op.Query}} {
		if part.dto == nil {
			continue
		}
		props, required := fields(reflect.TypeOf(part.dto), part.tag, map[reflect.Type]bool{})
		for _, name := range slices.Sorted(maps.Keys(props)) {
			prop := props[name]
			params = append(params, object{"name": name, "in": part.in, "required": part.in == "path" || required[name], "schema": prop})
		}
	}
	if isAPI(api) {
		params = d.apiParameters(method, params, responses)
	}
	if len(params) > 0 {
		spec["parameters"] = params
	}
	if op.JSON != nil || op.Form != nil {
		content := object{}
		if op.JSON != nil {
			content["application/json"] = object{"schema": schema(reflect.TypeOf(op.JSON), map[reflect.Type]bool{})}
		}
		if op.Form != nil {
			form := object{"schema": structure(reflect.TypeOf(op.Form), "form", map[reflect.Type]bool{})}
			content["application/x-www-form-urlencoded"] = form
			content["multipart/form-data"] = form
		}
		spec["requestBody"] = object{"required": true, "content": content}
	}
}

func (d *Document) apiParameters(method string, params []object, responses object) []object {
	addError := func(status, description string) {
		// 同一 HTTP 状态可以同时表示业务冲突和中间件拒绝。
		if existing, ok := responses[status].(object); ok {
			previous := existing["description"].(string)
			if previous == "" {
				existing["description"] = description
			} else if !slices.Contains(strings.Split(previous, "；"), description) {
				existing["description"] = previous + "；" + description
			}
		} else {
			responses[status] = response(description, object{"nullable": true, "type": "object"})
		}
	}
	if d.session.Enabled {
		params = append(params, object{"in": "cookie", "name": d.cookie, "required": d.session.RequireLogin, "schema": object{"type": "string"}})
		addError("401", "会话无效或已过期（40100）")
	}
	if d.limited {
		addError("429", "请求过于频繁（42900）")
	}
	if d.idempotency.Applies(method) {
		params = append(params, object{"in": "header", "name": "Idempotency-Key", "required": d.idempotency.RequireKey, "schema": object{"type": "string", "maxLength": 128}})
		addError("400", "参数校验失败（40000）")
		addError("409", "请勿重复提交（40900）")
	}
	if d.session.Enabled || d.limited || d.idempotency.Applies(method) {
		addError("503", "服务暂不可用（50300）")
	}
	return params
}

func response(description string, data object) object {
	body := object{"type": "object", "properties": object{"code": object{"type": "integer"}, "msg": object{"type": "string"}, "timestamp": object{"type": "integer", "format": "int64"}, "data": data}}
	return object{"description": description, "content": object{"application/json": object{"schema": body}}}
}

func (d *Document) Mount(r *gin.Engine, title string) {
	spec := object{"openapi": "3.0.3", "info": object{"title": title, "version": "v1"}, "paths": d.paths}
	r.GET("/openapi.json", func(c *gin.Context) { c.JSON(http.StatusOK, spec) })
	r.StaticFS("/docs/assets", http.FS(files.FS))
	r.GET("/docs", func(c *gin.Context) {
		c.Data(200, "text/html; charset=utf-8", []byte(`<!doctype html><html lang="zh"><meta charset="utf-8"><title>GoZen API</title><link rel="stylesheet" href="/docs/assets/swagger-ui.css"><div id="swagger-ui"></div><script src="/docs/assets/swagger-ui-bundle.js"></script><script>SwaggerUIBundle({url:"/openapi.json",dom_id:"#swagger-ui",validatorUrl:null})</script></html>`))
	})
}
