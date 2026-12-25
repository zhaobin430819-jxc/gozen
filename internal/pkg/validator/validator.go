package validator

import (
	"errors"
	"reflect"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/locales/en"
	"github.com/go-playground/locales/zh"
	ut "github.com/go-playground/universal-translator"
	validate "github.com/go-playground/validator/v10"
	english "github.com/go-playground/validator/v10/translations/en"
	chinese "github.com/go-playground/validator/v10/translations/zh"
	"gozen.com/framework/internal/pkg/i18n"
	"net/http"
)

type Validator struct {
	engine  *validate.Validate
	indexes *regexp.Regexp
	zh, en  ut.Translator
}

// Option 仅在构造校验器时注册规则与翻译。
type Option func(*validate.Validate, ut.Translator, ut.Translator) error

func New(options ...Option) (*Validator, error) {
	cn, us := zh.New(), en.New()
	translations := ut.New(cn, cn, us)
	zhTr, _ := translations.GetTranslator("zh")
	enTr, _ := translations.GetTranslator("en")
	v := validate.New(validate.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(f reflect.StructField) string {
		for _, tag := range []string{"json", "form", "uri"} {
			name, _, _ := strings.Cut(f.Tag.Get(tag), ",")
			if name != "" && name != "-" {
				return name
			}
		}
		return ""
	})
	if err := chinese.RegisterDefaultTranslations(v, zhTr); err != nil {
		return nil, err
	}
	if err := english.RegisterDefaultTranslations(v, enTr); err != nil {
		return nil, err
	}
	for _, opt := range options {
		if err := opt(v, zhTr, enTr); err != nil {
			return nil, err
		}
	}
	return &Validator{
		engine: v, zh: zhTr, en: enTr,
		indexes: regexp.MustCompile(`\[[0-9]+\]`),
	}, nil
}

type Failure struct {
	TooLarge bool              `json:"-"`
	Fields   map[string]string `json:"fields"`
	Language string            `json:"-"`
}

func (v *Validator) JSON(c *gin.Context, dst any) *Failure {
	return v.validateBound(c, dst, c.ShouldBindJSON(dst))
}

func (v *Validator) Query(c *gin.Context, dst any) *Failure {
	return v.validateBound(c, dst, c.ShouldBindQuery(dst))
}

// Form 仅从请求体读取表单，避免同名的查询参数绕过必填校验。
func (v *Validator) Form(c *gin.Context, dst any) *Failure {
	var binder binding.Binding = binding.FormPost
	if c.ContentType() == gin.MIMEMultipartPOSTForm {
		binder = binding.FormMultipart
	}
	return v.validateBound(c, dst, c.ShouldBindWith(dst, binder))
}

// Path 使用路由中的参数名和 DTO 的 uri 标签绑定。
func (v *Validator) Path(c *gin.Context, dst any) *Failure {
	return v.validateBound(c, dst, c.ShouldBindUri(dst))
}

// 按请求头的语言权重选择翻译器，业务参数不参与选择。
func (v *Validator) translator(header string) ut.Translator {
	if i18n.Locale(header) == "en" {
		return v.en
	}
	return v.zh
}

// Gin 负责绑定，绑定成功后由注入的 validator/v10 执行一次 validate 规则。
func (v *Validator) validateBound(c *gin.Context, dst any, err error) *Failure {
	if err == nil {
		err = v.engine.StructCtx(c.Request.Context(), dst)
	}
	if err == nil {
		return nil
	}
	tr := v.translator(c.GetHeader("Accept-Language"))
	bad := &Failure{Language: tr.Locale(), Fields: make(map[string]string)}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		bad.TooLarge = true
		return bad
	}
	var fields validate.ValidationErrors
	if !errors.As(err, &fields) {
		bad.Fields["_"] = "请求参数格式错误"
		if bad.Language == "en" {
			bad.Fields["_"] = "Invalid request format"
		}
		return bad
	}
	var messages Messages
	if provider, ok := dst.(messageProvider); ok {
		messages = provider.ValidationMessages()
	}
	for _, f := range fields {
		key := f.Namespace()
		if _, path, ok := strings.Cut(key, "."); ok {
			key = path
		}
		// 只在查找文案时归一化下标，响应中保留具体出错位置。
		pattern := v.indexes.ReplaceAllString(key, "[]")
		bad.Fields[key] = messages.format(pattern, f, tr)
	}
	return bad
}
