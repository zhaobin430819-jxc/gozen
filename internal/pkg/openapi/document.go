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
)

type object = map[string]any
type Document struct{ paths map[string]object }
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
