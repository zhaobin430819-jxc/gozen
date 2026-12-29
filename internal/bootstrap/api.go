package bootstrap

import (
	"errors"

	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/apistate"
	"gozen.com/framework/internal/pkg/httpkit"
)

// ConfigureAPI 在注册路由前组装本端中间件。业务认证可以补充身份或提前拒绝请求。
func (d *Dependencies) ConfigureAPI(name string, c config.Config, custom []gin.HandlerFunc) error {
	if !c.UsesAPIState() {
		d.API = custom
		return nil
	}
	var store interface {
		httpkit.Records
		httpkit.Counter
	}
	switch c.APIState.Driver {
	case "memory":
		store = apistate.NewMemory(c.APIState.MaxEntries)
	case "redis":
		client, ok := d.Resources.Redis(c.APIState.Instance)
		if !ok {
			return errors.New("API state redis instance unavailable")
		}
		store = client
	default:
		return errors.New("invalid API state driver")
	}
	prefix := "gozen:api:v1:" + c.APIState.Namespace + ":" + c.Env + ":" + name + ":"
	cookie := c.SessionCookieName(name)
	w := d.HTTP.Writer
	var chain []gin.HandlerFunc
	if c.RateLimit.Enabled {
		chain = append(chain, httpkit.RateLimit(store, c.RateLimit, prefix, w))
	}
	if c.Session.Enabled {
		d.Sessions = httpkit.NewSessions(store, c.Session, prefix, cookie, c.Server.Prefix)
		chain = append(chain, d.Sessions.Middleware(w))
	}
	if c.Idempotency.Enabled && len(custom) > 0 {
		chain = append(chain, httpkit.FinalizeIdempotency)
	}
	chain = append(chain, custom...)
	if c.Idempotency.Enabled {
		chain = append(chain, httpkit.Idempotency(store, c.Idempotency, prefix, w, d.Logger))
	}
	d.CORS.Idempotency = c.Idempotency.Enabled
	d.CORS.RateLimit = c.RateLimit.Enabled
	if d.HTTP.Docs != nil {
		chain = append(chain, d.HTTP.Docs.ConfigureAPI(cookie, c.Session, c.RateLimit, c.Idempotency))
	}
	d.API = chain
	return nil
}
