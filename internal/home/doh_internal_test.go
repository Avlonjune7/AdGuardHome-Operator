package home

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/aghhttp"
	"github.com/AdguardTeam/AdGuardHome/internal/aghnet"
	"github.com/AdguardTeam/AdGuardHome/internal/aghtls"
	"github.com/AdguardTeam/AdGuardHome/internal/aghuser"
	"github.com/AdguardTeam/AdGuardHome/internal/dhcpd"
	"github.com/AdguardTeam/AdGuardHome/internal/dnsforward"
	"github.com/AdguardTeam/AdGuardHome/internal/filtering"
	"github.com/AdguardTeam/AdGuardHome/internal/querylog"
	"github.com/AdguardTeam/AdGuardHome/internal/schedule"
	"github.com/AdguardTeam/golibs/netutil"
	"github.com/AdguardTeam/golibs/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/dns/dnsmessage"
)

func TestDoHConfig_effectiveRoutes(t *testing.T) {
	t.Parallel()

	// An explicitly configured alias is not registered twice, and an absent
	// standard method is not added to the alias.
	conf := &doHConfig{Routes: []string{"POST /dns-query", "POST /ai", "GET /custom"}}
	assert.Equal(t, conf.Routes, conf.effectiveRoutes())

	conf.Routes = []string{"GET /dns-query", "POST /dns-query/{ClientID}"}
	assert.Equal(t, []string{"GET /dns-query", "POST /dns-query/{ClientID}", "GET /ai"}, conf.effectiveRoutes())

	conf.Routes = nil
	assert.Empty(t, conf.effectiveRoutes())
}

func TestDoHShortPath(t *testing.T) {
	t.Parallel()

	const (
		domain       = "doh.example"
		forwardedIP  = "8.8.4.4"
		otherIP      = "8.8.4.5"
		blockedIP    = "1.1.1.1"
		defaultIP    = "192.0.2.42"
		telecomIP    = "192.0.2.43"
		dnsMediaType = "application/dns-message"
	)

	ctx := testutil.ContextWithTimeout(t, 5*testTimeout)
	mux := http.NewServeMux()
	reg := aghhttp.NewDefaultRegistrar(mux, func(_ string, h http.HandlerFunc) http.Handler { return h })
	dir := t.TempDir()
	snapshot := []byte(`{"lists":{"cmcc":["9.9.9.0/24"],"unicom":["1.1.1.0/24"],"chinanet":["8.8.4.0/24"]}}`)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "operators.json"), snapshot, 0o600))
	filter, err := filtering.New(&filtering.Config{
		Logger:               testLogger,
		DataDir:              dir,
		HTTPReg:              reg,
		BlockingMode:         filtering.BlockingModeDefault,
		BlockedServices:      &filtering.BlockedServices{Schedule: schedule.EmptyWeekly()},
		ApplyClientFiltering: func(_ string, _ netip.Addr, _ *filtering.Settings) {},
		Rewrites: []*filtering.LegacyRewrite{
			{Domain: domain, Answer: defaultIP, Enabled: true},
			{Domain: domain, Answer: telecomIP, Operator: "chinanet", Enabled: true},
		},
		RewritesEnabled:   true,
		ProtectionEnabled: true,
	}, nil)
	require.NoError(t, err)
	t.Cleanup(filter.Close)
	filter.SetEnabled(true)
	filter.RegisterFilteringHandlers()

	ignored, err := aghnet.NewIgnoreEngine(nil, false)
	require.NoError(t, err)

	ql, err := querylog.New(querylog.Config{
		Logger:      testLogger,
		Ignored:     ignored,
		Anonymizer:  aghnet.NewIPMut(nil),
		HTTPReg:     reg,
		BaseDir:     dir,
		RotationIvl: time.Hour,
		MemSize:     16,
		Enabled:     true,
	})
	require.NoError(t, err)
	require.NoError(t, ql.Start(ctx))
	testutil.CleanupAndRequireSuccess(t, func() error { return ql.Shutdown(ctx) })

	dhcp, err := dhcpd.Create(ctx, &dhcpd.ServerConfig{Logger: testLogger, DataDir: dir, HTTPReg: reg})
	require.NoError(t, err)
	server, err := dnsforward.NewServer(dnsforward.DNSCreateParams{
		Logger:            testLogger,
		QueryLog:          ql,
		DNSFilter:         filter,
		DHCPServer:        dhcp,
		TLSConfigProvider: aghtls.EmptyTLSConfigProvider{},
	})
	require.NoError(t, err)
	require.NoError(t, server.Prepare(ctx, &dnsforward.ServerConfig{
		UpstreamTimeout: testTimeout,
		TLSConf:         &dnsforward.TLSConfig{},
		ServePlainDNS:   true,
		UDPListenAddrs:  []*net.UDPAddr{{IP: net.IPv4(127, 0, 0, 1)}},
		TCPListenAddrs:  []*net.TCPAddr{{IP: net.IPv4(127, 0, 0, 1)}},
		Config: dnsforward.Config{
			ClientsContainer:  dnsforward.EmptyClientsContainer{},
			DisallowedClients: []string{blockedIP},
			EDNSClientSubnet:  &dnsforward.EDNSClientSubnet{},
			TrustedProxies:    []netutil.Prefix{{Prefix: netip.MustParsePrefix("127.0.0.1/32")}},
			UpstreamDNS:       []string{"127.0.0.1:1"},
			UpstreamMode:      dnsforward.UpstreamModeLoadBalance,
		},
	}))
	require.NoError(t, server.Start(ctx))
	testutil.CleanupAndRequireSuccess(t, func() error {
		return server.Stop(testutil.ContextWithTimeout(t, testTimeout))
	})

	// Simulate an existing configuration that was saved before the alias.
	doh := &doHConfig{Routes: []string{"GET /dns-query", "POST /dns-query", "POST /dns-query/{ClientID}"}}
	routes := doh.effectiveRoutes()
	for _, route := range routes {
		mux.Handle(route, server)
	}

	users := newTestUsersDB()
	users.onAll = func(_ context.Context) ([]*aghuser.User, error) {
		return []*aghuser.User{{Login: testUsername}}, nil
	}
	mw := newAuthMiddlewareDefault(&authMiddlewareDefaultConfig{
		logger:      testLogger,
		mux:         mux,
		rateLimiter: emptyRateLimiter{},
		sessions:    newTestSessionStorage(),
		users:       users,
		doHRoutes:   routes,
	})
	https := httptest.NewTLSServer(mw.Wrap(mux))
	t.Cleanup(https.Close)
	client := https.Client()
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

	// Match the headers and wire-format DNS question from Hopline's probe.
	question := dnsmessage.Question{
		Name:  dnsmessage.MustNewName(domain + "."),
		Type:  dnsmessage.TypeA,
		Class: dnsmessage.ClassINET,
	}
	message := dnsmessage.Message{
		Header:    dnsmessage.Header{RecursionDesired: true},
		Questions: []dnsmessage.Question{question},
	}
	body, err := message.Pack()
	require.NoError(t, err)

	post := func(path, source string) (res dnsmessage.Message) {
		t.Helper()

		r, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, https.URL+path, bytes.NewReader(body))
		require.NoError(t, reqErr)
		r.Header.Set("Content-Type", dnsMediaType)
		r.Header.Set("Accept", dnsMediaType)
		if source != "" {
			r.Header.Set("X-Forwarded-For", source)
		}
		resp, reqErr := client.Do(r)
		require.NoError(t, reqErr)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Empty(t, resp.Header.Get("Location"))
		assert.Equal(t, dnsMediaType, resp.Header.Get("Content-Type"))

		raw, reqErr := io.ReadAll(resp.Body)
		require.NoError(t, reqErr)
		require.NoError(t, res.Unpack(raw))
		assert.True(t, res.Response)
		assert.Equal(t, message.ID, res.ID)
		assert.Equal(t, message.Questions, res.Questions)

		return res
	}
	old := post("/dns-query", forwardedIP)
	short := post("/ai", forwardedIP)
	assert.Equal(t, old, short)
	assert.Equal(t, old, post("/dns-query/test-client", forwardedIP))

	answer := func(res dnsmessage.Message, ip string) {
		t.Helper()

		assert.Equal(t, dnsmessage.RCodeSuccess, res.RCode)
		require.Len(t, res.Answers, 1)
		assert.Equal(t, &dnsmessage.AResource{A: netip.MustParseAddr(ip).As4()}, res.Answers[0].Body)
	}
	answer(short, telecomIP)
	answer(post("/ai", otherIP), telecomIP)

	w := httptest.NewRecorder()
	overrideBody := fmt.Sprintf(`{"ip":%q,"operator":""}`, forwardedIP)
	mux.ServeHTTP(w, httptest.NewRequest(
		http.MethodPut,
		"/control/rewrite/operator/overrides/update",
		bytes.NewBufferString(overrideBody),
	))
	require.Equal(t, http.StatusNoContent, w.Code)
	answer(post("/ai", forwardedIP), defaultIP)
	answer(post("/dns-query", otherIP), telecomIP)

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(
		http.MethodGet,
		"/control/rewrite/operator/lookup?ip="+forwardedIP,
		nil,
	))
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(
		t,
		fmt.Sprintf(`{"ip":%q,"automatic":"chinanet","effective":"","overridden":true}`, forwardedIP),
		w.Body.String(),
	)

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(
		http.MethodDelete,
		"/control/rewrite/operator/overrides/delete?ip="+forwardedIP,
		nil,
	))
	require.Equal(t, http.StatusNoContent, w.Code)
	answer(post("/ai", forwardedIP), telecomIP)
	answer(post("/ai", otherIP), telecomIP)

	for _, route := range []string{"/dns-query", "/ai"} {
		assert.Equal(t, dnsmessage.RCodeRefused, post(route, blockedIP).RCode)
		answer(post(route, ""), defaultIP)
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/control/querylog", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var logs struct {
		Data []struct {
			IP       string               `json:"client"`
			Protocol querylog.ClientProto `json:"client_proto"`
			ClientID string               `json:"client_id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &logs))
	wantIPs := []string{
		"127.0.0.1", "127.0.0.1",
		otherIP, forwardedIP, otherIP, forwardedIP, otherIP,
		forwardedIP, forwardedIP, forwardedIP,
	}
	require.Len(t, logs.Data, len(wantIPs))
	for i, entry := range logs.Data {
		assert.Equal(t, wantIPs[i], entry.IP)
		assert.Equal(t, querylog.ClientProtoDoH, entry.Protocol)
	}
	assert.Equal(t, "test-client", logs.Data[7].ClientID)
}
