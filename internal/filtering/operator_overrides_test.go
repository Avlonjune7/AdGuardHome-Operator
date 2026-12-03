package filtering

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/AdguardTeam/AdGuardHome/internal/aghhttp"
	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"
)

func TestOperatorOverrides(t *testing.T) {
	const (
		lookup        = "/control/rewrite/operator/lookup?ip="
		list          = "/control/rewrite/operator/overrides"
		update        = list + "/update"
		remove        = list + "/delete?ip="
		clientIP      = "114.80.0.8"
		otherIP       = "114.80.0.9"
		ipv6          = "240e::8"
		host          = "operator.example"
		defaultAnswer = "192.0.2.1"
		telecomAnswer = "192.0.2.2"
		mobileAnswer  = "192.0.2.3"
		unicomAnswer  = "192.0.2.4"
	)

	dir := t.TempDir()
	prefixes := map[string]string{
		"/china-operator-ip/cmcc46.txt":     "36.128.0.0/24",
		"/china-operator-ip/unicom46.txt":   "123.112.0.0/24",
		"/china-operator-ip/chinanet46.txt": "114.80.0.0/24\n240e::/32",
		"/china-operator-ip/china46.txt":    "114.80.0.0/24\n240e::/32",
	}
	client := &http.Client{Transport: operatorTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(prefixes[r.URL.Path])),
		}, nil
	})}
	newFilter := func() (d *DNSFilter, mux *http.ServeMux) {
		t.Helper()

		mux = http.NewServeMux()
		reg := aghhttp.NewDefaultRegistrar(mux, func(method string, h http.HandlerFunc) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method {
					http.Error(w, "unexpected method", http.StatusMethodNotAllowed)

					return
				}
				h.ServeHTTP(w, r)
			})
		})
		d, _ = newForTest(t, &Config{
			DataDir:         dir,
			HTTPClient:      client,
			HTTPReg:         reg,
			RewritesEnabled: true,
			Rewrites: []*LegacyRewrite{
				{Domain: host, Answer: defaultAnswer, Enabled: true},
				{Domain: host, Answer: telecomAnswer, Operator: operatorTelecom, Enabled: true},
				{Domain: host, Answer: mobileAnswer, Operator: operatorMobile, Enabled: true},
				{Domain: host, Answer: unicomAnswer, Operator: operatorUnicom, Enabled: true},
			},
		}, nil)
		d.RegisterFilteringHandlers()
		t.Cleanup(d.Close)

		return d, mux
	}

	d, mux := newFilter()
	call := func(method, path, body string, status int) string {
		t.Helper()

		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		require.Equal(t, status, w.Code, w.Body.String())

		return w.Body.String()
	}
	checkAnswer := func(ip, answer string) {
		t.Helper()

		res, err := d.CheckHost(host, dns.TypeA, &Settings{
			FilteringEnabled: true,
			ClientIP:         netip.MustParseAddr(ip),
		})
		require.NoError(t, err)
		require.Equal(t, Rewritten, res.Reason)
		require.Equal(t, []netip.Addr{netip.MustParseAddr(answer)}, res.IPList)
	}
	get := func(path, want string) {
		t.Helper()

		require.JSONEq(t, want, call(http.MethodGet, path, "", http.StatusOK))
	}

	require.NoError(t, d.operators.refresh(t.Context()))
	checkAnswer(clientIP, telecomAnswer)
	checkAnswer(otherIP, telecomAnswer)
	get(list, `[]`)
	get(lookup+ipv6, `{"ip":"240e::8","automatic":"chinanet","effective":"chinanet","overridden":false}`)

	forceDefault := `{"ip":"114.80.0.8","operator":""}`
	call(http.MethodPut, update, forceDefault, http.StatusNoContent)
	get(lookup+clientIP, `{"ip":"114.80.0.8","automatic":"chinanet","effective":"","overridden":true}`)
	get(lookup+"::ffff:"+clientIP, `{"ip":"114.80.0.8","automatic":"chinanet","effective":"","overridden":true}`)
	require.Equal(t, operatorTelecom, d.ClientOperator(netip.MustParseAddr(clientIP)))
	checkAnswer(clientIP, defaultAnswer)
	checkAnswer(otherIP, telecomAnswer)

	call(http.MethodDelete, remove+clientIP, "", http.StatusNoContent)
	checkAnswer(clientIP, telecomAnswer)
	checkAnswer(otherIP, telecomAnswer)
	get(list, `[]`)

	call(http.MethodPut, update, forceDefault, http.StatusNoContent)
	call(http.MethodPut, update, `{"ip":"240e:0:0:0:0:0:0:8","operator":"overseas"}`, http.StatusNoContent)
	call(http.MethodPut, update, `{"ip":"240e::8","operator":"unicom"}`, http.StatusNoContent)
	get(lookup+ipv6, `{"ip":"240e::8","automatic":"chinanet","effective":"unicom","overridden":true}`)
	checkAnswer(ipv6, unicomAnswer)

	d.Close()
	d, mux = newFilter()
	get(list, `[{"ip":"114.80.0.8","operator":""},{"ip":"240e::8","operator":"unicom"}]`)
	checkAnswer(clientIP, defaultAnswer)
	checkAnswer(otherIP, telecomAnswer)
	checkAnswer(ipv6, unicomAnswer)

	// The refreshed library now classifies the overridden IPv4 as mobile.
	prefixes["/china-operator-ip/cmcc46.txt"] += "\n114.80.0.8/32"
	prefixes["/china-operator-ip/chinanet46.txt"] = "114.80.0.9/32\n240e::/32"
	require.NoError(t, d.operators.refresh(t.Context()))
	get(lookup+clientIP, `{"ip":"114.80.0.8","automatic":"cmcc","effective":"","overridden":true}`)
	get(lookup+ipv6, `{"ip":"240e::8","automatic":"chinanet","effective":"unicom","overridden":true}`)
	checkAnswer(clientIP, defaultAnswer)
	checkAnswer(otherIP, telecomAnswer)
	checkAnswer(ipv6, unicomAnswer)

	call(http.MethodGet, lookup+"114.80.0.0/24", "", http.StatusBadRequest)
	call(http.MethodDelete, remove+"operator.example", "", http.StatusBadRequest)
	for _, body := range []string{
		`{"ip":"114.80.0.8"}`,
		`{"ip":"114.80.0.8","operator":null}`,
		`{"ip":"114.80.0.8","operator":"auto"}`,
		`{"ip":"114.80.0.0/24","operator":""}`,
	} {
		call(http.MethodPut, update, body, http.StatusBadRequest)
	}
	get(list, `[{"ip":"114.80.0.8","operator":""},{"ip":"240e::8","operator":"unicom"}]`)

	call(http.MethodDelete, remove+clientIP, "", http.StatusNoContent)
	checkAnswer(clientIP, mobileAnswer)
}
