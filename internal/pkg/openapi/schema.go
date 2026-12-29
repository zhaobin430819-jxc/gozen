package openapi

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

func schema(t reflect.Type, seen map[reflect.Type]bool) object {
	if t == nil || seen[t] {
		return object{}
	}
	seen[t] = true
	defer delete(seen, t)
	switch t.Kind() {
	case reflect.Pointer:
		return schema(t.Elem(), seen)
	case reflect.Array, reflect.Slice:
		return object{"type": "array", "items": schema(t.Elem(), seen)}
	case reflect.Struct:
		if t.PkgPath() == "time" && t.Name() == "Time" {
			return object{"type": "string", "format": "date-time"}
		}
		return structure(t, "json", seen)
	case reflect.Bool:
		return object{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return object{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return object{"type": "number"}
	case reflect.String:
		return object{"type": "string"}
	case reflect.Map:
		return object{"type": "object", "additionalProperties": schema(t.Elem(), seen)}
	}
	return object{}
}
func structure(t reflect.Type, tag string, seen map[reflect.Type]bool) object {
	props, req := fields(t, tag, seen)
	result := object{"type": "object", "properties": props}
	var keys []string
	for k := range req {
		keys = append(keys, k)
	}
	if len(keys) > 0 {
		slices.Sort(keys)
		result["required"] = keys
	}
	return result
}

func fields(t reflect.Type, tag string, seen map[reflect.Type]bool) (object, map[string]bool) {
	props, required := object{}, map[string]bool{}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return props, required
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get(tag), ",")
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		prop := schema(f.Type, seen)
		for _, rule := range strings.Split(f.Tag.Get("validate"), ",") {
			k, value, _ := strings.Cut(rule, "=")
			switch k {
			case "required":
				required[name] = true
			case "oneof":
				prop["enum"] = strings.Fields(value)
			case "min", "max":
				if prop["type"] == "number" {
					if _, err := strconv.ParseFloat(value, 64); err == nil && json.Valid([]byte(value)) {
						prop[k+"imum"] = json.Number(value)
					}
					continue
				}
				n, err := strconv.Atoi(value)
				if err != nil {
					continue
				}
				switch prop["type"] {
				case "integer":
					prop[k+"imum"] = n
				case "string":
					prop[k+"Length"] = n
				case "array":
					prop[k+"Items"] = n
				}
			}
		}
		if example := f.Tag.Get("example"); example != "" {
			if value, ok := exampleValue(f.Type, example); ok {
				prop["example"] = value
			}
		}
		props[name] = prop
	}
	return props, required
}

// exampleValue 按字段位宽校验数值，避免把大整数转成浮点数或输出无法绑定的示例。
func exampleValue(t reflect.Type, raw string) (any, bool) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v, err := strconv.ParseInt(raw, 10, t.Bits())
		return v, err == nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v, err := strconv.ParseUint(raw, 10, t.Bits())
		return v, err == nil
	case reflect.Float32, reflect.Float64:
		_, err := strconv.ParseFloat(raw, t.Bits())
		return json.Number(raw), err == nil && json.Valid([]byte(raw))
	case reflect.Bool:
		v, err := strconv.ParseBool(raw)
		return v, err == nil
	default:
		return raw, true
	}
}
