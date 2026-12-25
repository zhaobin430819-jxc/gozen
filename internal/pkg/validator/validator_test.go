package validator

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	ut "github.com/go-playground/universal-translator"
	validate "github.com/go-playground/validator/v10"
)

type contact struct {
	Email string `json:"email" validate:"required,email"`
}

type input struct {
	Entries []contact `json:"contacts" validate:"dive"`
	User    string    `json:"user" validate:"min=3"`
}

func (input) ValidationMessages() Messages {
	return Messages{
		"contacts[].email":          {EN: "Invalid {field}"},
		"contacts[].email.required": {EN: "Missing {field}"},
		"user.min":                  {ZH: "{field} 最少 {param} 个字符"},
	}
}

func TestMessagePriority(t *testing.T) {
	v, err := New()
	if err != nil {
		t.Fatal(err)
	}
	validate := func(lang string) map[string]string {
		t.Helper()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/", strings.NewReader(`{"contacts":[{},{"email":"bad"}]}`))
		c.Request.Header.Set("Accept-Language", lang)
		var dst input
		bad := v.JSON(c, &dst)
		if bad == nil {
			t.Fatal("预期校验失败")
		}
		return bad.Fields
	}
	en := validate("en-US")
	if en["contacts[0].email"] != "Missing email" || en["contacts[1].email"] != "Invalid email" || !strings.Contains(en["user"], "at least 3") {
		t.Fatal(en)
	}
	zh := validate("zh")
	if zh["user"] != "user 最少 3 个字符" || !strings.Contains(zh["contacts[0].email"], "必填") {
		t.Fatal(zh)
	}
}

func TestFormValidatesOnceWithRequestContext(t *testing.T) {
	type form struct {
		Name string `form:"name" validate:"checkname"`
	}
	calls := 0
	type marker struct{}
	v, err := New(func(engine *validate.Validate, _, _ ut.Translator) error {
		return engine.RegisterValidationCtx("checkname", func(ctx context.Context, field validate.FieldLevel) bool {
			calls++
			return ctx.Value(marker{}) == "request" && field.Field().String() == "Ada"
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body  string
		valid bool
		calls int
	}{
		{"name=Ada", true, 1},
		{"name=Bob", false, 1},
		{"name=%zz", false, 0},
	} {
		calls = 0
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx := context.WithValue(t.Context(), marker{}, "request")
		c.Request = httptest.NewRequestWithContext(ctx, "POST", "/", strings.NewReader(tc.body))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		bad := v.Form(c, &form{})
		if (bad == nil) != tc.valid || calls != tc.calls {
			t.Errorf("%s 校验结果为 %v，执行了 %d 次", tc.body, bad, calls)
		}
	}
}
