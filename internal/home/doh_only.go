package home

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/AdguardTeam/golibs/netutil/httputil"
)

func (c *tlsConfigSettings) validateSeparation() error {
	if c.HTTPSDoHOnly && c.ForceHTTPS {
		return errors.New("HTTPS 仅用于 DoH 时不能开启管理页面 HTTPS 自动重定向")
	}
	return nil
}

// Use a separate router so authenticated requests cannot reach management
// handlers. ServeMux must do the actual dispatch to populate ClientID.
func dohOnlyHandler(routes []string, dns http.Handler) http.Handler {
	mux := http.NewServeMux()
	for _, route := range routes {
		mux.Handle(route, dns)
	}
	return limitRequestBody(mux)
}

func (web *webAPI) wrapTLSMux(l *slog.Logger) http.Handler {
	shared := web.wrapMux(l)
	private := httputil.NewLogMiddleware(l, slog.LevelDebug).Wrap(
		dohOnlyHandler(config.HTTPConfig.DoH.effectiveRoutes(), globalContext.dnsServer),
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Also enforce a change on existing keep-alive connections during shutdown.
		web.tlsManager.mu.Lock()
		only := web.tlsManager.extTLSConf.HTTPSDoHOnly
		web.tlsManager.mu.Unlock()
		if only {
			private.ServeHTTP(w, r)
			return
		}
		shared.ServeHTTP(w, r)
	})
}
