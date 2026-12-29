package httpkit

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/cache"
	"gozen.com/framework/internal/pkg/errcode"
	"gozen.com/framework/internal/pkg/response"
)

type Records interface {
	Get(context.Context, string) ([]byte, error)
	SetIfAbsent(context.Context, string, []byte, time.Duration) (bool, error)
	DeleteIfEqual(context.Context, string, []byte) error
}

type Sessions struct {
	store              Records
	cfg                config.Session
	prefix, name, path string
}

type subjectKey struct{}
type sessionKey struct{}
type sessionRecord struct{ key, subject string }

// WithSubject 供业务认证成功后设置稳定身份，后续幂等检查优先使用该身份。
func WithSubject(ctx context.Context, subject string) context.Context {
	return context.WithValue(ctx, subjectKey{}, subject)
}

func Subject(ctx context.Context) string {
	s, _ := ctx.Value(subjectKey{}).(string)
	return s
}

func NewSessions(store Records, cfg config.Session, prefix, name, path string) *Sessions {
	return &Sessions{store: store, cfg: cfg, prefix: prefix + "session:", name: name, path: path}
}

func (s *Sessions) cookie(c *gin.Context, token string) {
	age := int(s.cfg.TTL / time.Second)
	if token == "" {
		age = -1
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: s.name, Value: token, Path: s.path,
		MaxAge: age, Secure: s.cfg.Secure, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (s *Sessions) bind(c *gin.Context, rec sessionRecord) {
	ctx := context.WithValue(c.Request.Context(), sessionKey{}, rec)
	c.Request = c.Request.WithContext(WithSubject(ctx, rec.subject))
}

// Issue 只接受业务已验证的身份。重新登录时先撤销旧会话，每次签发全新的随机凭据。
func (s *Sessions) Issue(c *gin.Context, subject string) error {
	if c.Writer.Written() || strings.TrimSpace(subject) == "" || len(subject) > 256 {
		return errors.New("invalid session subject or response already sent")
	}
	if err := s.remove(c); err != nil {
		return err
	}
	token := rand.Text()
	key := s.prefix + digest(token)
	ok, err := s.store.SetIfAbsent(c.Request.Context(), key, []byte(subject), s.cfg.TTL)
	if err != nil || !ok {
		return errcode.New(errcode.Unavailable, err)
	}
	s.bind(c, sessionRecord{key, subject})
	s.cookie(c, token)
	return nil
}

func (s *Sessions) remove(c *gin.Context) error {
	ctx := c.Request.Context()
	if rec, ok := ctx.Value(sessionKey{}).(sessionRecord); ok && rec.key != "" {
		if err := s.store.DeleteIfEqual(ctx, rec.key, []byte(rec.subject)); err != nil {
			return errcode.New(errcode.Unavailable, err)
		}
		s.bind(c, sessionRecord{})
	}
	return nil
}

// Revoke 在后端删除成功后才让客户端清除凭据。
func (s *Sessions) Revoke(c *gin.Context) error {
	if c.Writer.Written() {
		return errors.New("response already sent")
	}
	if err := s.remove(c); err != nil {
		return err
	}
	s.cookie(c, "")
	return nil
}

var tokenFormat = regexp.MustCompile(`^[A-Z2-7]{26,128}$`)

func (s *Sessions) Middleware(w *response.Writer) gin.HandlerFunc {
	return func(c *gin.Context) {
		cookies := c.Request.CookiesNamed(s.name)
		if len(cookies) == 0 && !s.cfg.RequireLogin {
			return
		}
		if len(cookies) == 1 && tokenFormat.MatchString(cookies[0].Value) {
			key := s.prefix + digest(cookies[0].Value)
			value, err := s.store.Get(c.Request.Context(), key)
			if err == nil && len(value) > 0 {
				s.bind(c, sessionRecord{key, string(value)})
				return
			}
			if !errors.Is(err, cache.ErrMiss) {
				w.Fail(c, errcode.New(errcode.Unavailable, err), nil)
				return
			}
		}
		// 旧请求的 401 可能晚于重新登录的响应到达，只有主动注销才清除 Cookie。
		w.Fail(c, errcode.New(errcode.Unauthorized, nil), nil)
	}
}
