//go:build integration && booking

package integration

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestGeneratedBooking 从生成的可执行文件启动服务，验证实际路由、中间件与文档一致。
func TestGeneratedBooking(t *testing.T) {
	dir := os.Getenv("GOZEN_BOOKING_DIR")
	if dir == "" {
		t.Fatal("请通过 make test-example 运行")
	}
	b := &instance{t: t, addr: address(t), exe: filepath.Join(dir, "bin", "booking_bff"), file: filepath.Join(dir, "configs", "booking_bff", "dev.yaml"), log: filepath.Join(dir, "run", "booking_bff", "dev", "booking_bff.log")}
	b.env = []string{"GIN_MODE=release", "BOOKING_BFF_SERVER_ADDR=" + b.addr, "BOOKING_BFF_IDEMPOTENCY_ENABLED=true"}
	b.run("start", b.file, true)
	t.Cleanup(func() { b.run("stop", b.file, true) })
	b.probe("/readyz", 200)
	client := http.Client{Timeout: 5 * time.Second}
	request := func(method, path, key, body string, status int, out any) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, "http://"+b.addr+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if err := json.NewDecoder(res.Body).Decode(out); err != nil || res.StatusCode != status {
			t.Fatalf("%s %s: %d %v %v", method, path, res.StatusCode, err, out)
		}
	}
	const root = "/api/booking/v1/bookings"
	var doc struct {
		Paths map[string]map[string]struct {
			RequestBody struct {
				Content map[string]struct {
					Schema struct {
						Properties map[string]struct{ Example json.RawMessage }
					}
				}
			}
			Responses map[string]struct{ Description string }
		}
	}
	request("GET", "/openapi.json", "", "", 200, &doc)
	post := doc.Paths[root]["post"]
	item := doc.Paths[root+"/{id}"]
	if _, ok := item["get"]; !ok {
		t.Fatal("缺少查询文档")
	}
	if _, ok := item["delete"]; !ok {
		t.Fatal("缺少取消文档")
	}
	desc := post.Responses["409"].Description
	if !strings.Contains(desc, "40900") || !strings.Contains(desc, "40901") {
		t.Fatal("冲突说明不完整", desc)
	}
	example := post.RequestBody.Content["application/json"].Schema.Properties["seat"].Example
	if string(example) != "3" {
		t.Fatalf("座位示例应为数字 3，得到 %s", example)
	}
	type reservation struct {
		ID   string
		Seat int
	}
	call := func(method, path, key string, status, code int) reservation {
		t.Helper()
		var result struct {
			Code int
			Data reservation
		}
		body := ""
		if method == "POST" {
			body = `{"seat":` + string(example) + "}"
		}
		request(method, root+path, key, body, status, &result)
		if result.Code != code {
			t.Fatalf("%s %s 业务码 %d，预期 %d", method, path, result.Code, code)
		}
		return result.Data
	}
	first := call("POST", "", "first", 200, 0)
	if first.ID == "" || first.Seat != 3 {
		t.Fatal(first)
	}
	path := "/" + first.ID
	if call("GET", path, "", 200, 0) != first {
		t.Fatal("查询结果不一致")
	}
	call("POST", "", "first", 409, 40900)
	call("POST", "", "conflict", 409, 40901)
	if call("DELETE", path, "cancel", 200, 0) != first {
		t.Fatal("取消结果不一致")
	}
	call("GET", path, "", 404, 40403)
	next := call("POST", "", "again", 200, 0)
	if next.ID == "" || next.ID == first.ID || next.Seat != 3 {
		t.Fatal("重新预约异常", next)
	}
}
