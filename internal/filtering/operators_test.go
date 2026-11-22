package filtering

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/aghtest"
	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"
)

func testOperatorSnapshot(t *testing.T) *operatorSnapshot {
	t.Helper()
	s := &operatorSnapshot{
		Lists: map[Operator][]netip.Prefix{
			operatorMobile:  {netip.MustParsePrefix("36.128.0.0/24"), netip.MustParsePrefix("2409:8000::/32")},
			operatorUnicom:  {netip.MustParsePrefix("123.112.0.0/24"), netip.MustParsePrefix("2408:8000::/32")},
			operatorTelecom: {netip.MustParsePrefix("114.80.0.0/24"), netip.MustParsePrefix("240e::/32")},
		},
		China: []netip.Prefix{
			netip.MustParsePrefix("36.128.0.0/25"),
			netip.MustParsePrefix("39.96.0.0/16"),
			netip.MustParsePrefix("2409:8000::/32"),
			netip.MustParsePrefix("2400:3200::/32"),
		},
	}
	require.NoError(t, s.prepare())
	return s
}

func TestOperatorLookup(t *testing.T) {
	s := testOperatorSnapshot(t)
	s.Lists[operatorUnicom] = append(s.Lists[operatorUnicom], netip.MustParsePrefix("36.128.0.128/25"))
	s.Lists[operatorMobile] = append(s.Lists[operatorMobile], netip.MustParsePrefix("192.0.2.0/24"))
	require.NoError(t, s.prepare())

	for _, tc := range []struct {
		ip   string
		want Operator
	}{
		{"36.128.0.1", operatorMobile},
		{"123.112.0.1", operatorUnicom},
		{"114.80.0.1", operatorTelecom},
		{"2409:8000::1", operatorMobile},
		{"2408:8000::1", operatorUnicom},
		{"240e::1", operatorTelecom},
		{"::ffff:36.128.0.1", operatorMobile},
		{"36.128.0.129", ""},
		{"39.96.0.1", ""},
		{"2400:3200::1", ""},
		{"::ffff:39.96.0.1", ""},
		{"8.8.8.8", operatorOverseas},
		{"2606:4700::1", operatorOverseas},
		{"::ffff:8.8.8.8", operatorOverseas},
		{"0.0.0.0", ""},
		{"10.0.0.1", ""},
		{"100.64.0.1", ""},
		{"127.0.0.1", ""},
		{"169.254.0.1", ""},
		{"192.0.2.1", ""},
		{"192.31.196.1", ""},
		{"192.52.193.1", ""},
		{"192.175.48.1", ""},
		{"::ffff:192.31.196.1", ""},
		{"::ffff:192.52.193.1", ""},
		{"::ffff:192.175.48.1", ""},
		{"198.18.0.1", ""},
		{"224.0.0.1", ""},
		{"240.0.0.1", ""},
		{"255.255.255.255", ""},
		{"::ffff:192.0.2.1", ""},
		{"::", ""},
		{"::1", ""},
		{"2001:db8:1::1", ""},
		{"3fff::1", ""},
		{"5f00::1", ""},
		{"fd00::1", ""},
		{"fe80::1%link", ""},
		{"fec0::1", ""},
		{"ff02::1", ""},
	} {
		require.Equal(t, tc.want, s.lookup(netip.MustParseAddr(tc.ip)), tc.ip)
	}
	require.Empty(t, s.lookup(netip.Addr{}))
}

func TestOperatorRewrites(t *testing.T) {
	d, _ := newForTest(t, nil, nil)
	t.Cleanup(d.Close)
	d.operators.snapshot.Store(testOperatorSnapshot(t))
	mobileRewrite := &LegacyRewrite{Domain: "example.org", Answer: "2.2.2.2", Operator: operatorMobile, Enabled: true}
	overseasRewrite := &LegacyRewrite{Domain: "example.org", Answer: "5.5.5.5", Operator: operatorOverseas, Enabled: true}
	d.conf.Rewrites = []*LegacyRewrite{
		{Domain: "example.org", Answer: "1.1.1.1", Enabled: true},
		mobileRewrite,
		{Domain: "example.org", Answer: "3.3.3.3", Operator: operatorUnicom, Enabled: true},
		{Domain: "example.org", Answer: "4.4.4.4", Operator: operatorTelecom, Enabled: true},
		{Domain: "example.org", Answer: "2001:db8::1", Enabled: true},
		{Domain: "alias.org", Answer: "example.org", Enabled: true},
		{Domain: "*.wild.org", Answer: "1.1.1.1", Enabled: true},
		{Domain: "*.wild.org", Answer: "2.2.2.2", Operator: operatorMobile, Enabled: true},
		overseasRewrite,
		{Domain: "ipv6.org", Answer: "1.1.1.1", Enabled: true},
		{Domain: "ipv6.org", Answer: "2001:db8::1", Enabled: true},
		{Domain: "ipv6.org", Answer: "2001:db8::5", Operator: operatorOverseas, Enabled: true},
	}
	require.NoError(t, d.prepareRewrites(context.Background()))
	for _, tc := range []struct {
		ip, host, answer string
		qtype            uint16
	}{
		{"36.128.0.1", "example.org", "2.2.2.2", dns.TypeA},
		{"123.112.0.1", "example.org", "3.3.3.3", dns.TypeA},
		{"114.80.0.1", "example.org", "4.4.4.4", dns.TypeA},
		{"10.0.0.1", "example.org", "1.1.1.1", dns.TypeA},
		{"36.128.0.1", "alias.org", "2.2.2.2", dns.TypeA},
		{"36.128.0.1", "sub.wild.org", "2.2.2.2", dns.TypeA},
		{"36.128.0.1", "example.org", "2001:db8::1", dns.TypeAAAA},
		{"8.8.8.8", "example.org", "5.5.5.5", dns.TypeA},
		{"8.8.8.8", "alias.org", "5.5.5.5", dns.TypeA},
		{"8.8.8.8", "sub.wild.org", "1.1.1.1", dns.TypeA},
		{"2606:4700::1", "example.org", "2001:db8::1", dns.TypeAAAA},
		{"2606:4700::1", "ipv6.org", "2001:db8::5", dns.TypeAAAA},
		{"2606:4700::1", "ipv6.org", "1.1.1.1", dns.TypeA},
	} {
		r := d.processRewrites(tc.host, tc.qtype, netip.MustParseAddr(tc.ip))
		require.Equal(t, []netip.Addr{netip.MustParseAddr(tc.answer)}, r.IPList, tc)
	}
	mobileRewrite.Enabled = false
	require.Equal(t, []netip.Addr{netip.MustParseAddr("1.1.1.1")}, d.processRewrites("example.org", dns.TypeA, netip.MustParseAddr("36.128.0.1")).IPList)
	overseasRewrite.Enabled = false
	require.Equal(t, []netip.Addr{netip.MustParseAddr("1.1.1.1")}, d.processRewrites("example.org", dns.TypeA, netip.MustParseAddr("8.8.8.8")).IPList)
	d.operators.snapshot.Store(nil)
	require.Equal(t, []netip.Addr{netip.MustParseAddr("1.1.1.1")}, d.processRewrites("example.org", dns.TypeA, netip.MustParseAddr("114.80.0.1")).IPList)
	require.Equal(t, operatorUnicom, cloneRewrites(d.conf.Rewrites)[2].Operator)
}

type operatorTransport func(*http.Request) (*http.Response, error)

func (f operatorTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOperatorLoadsLegacySnapshot(t *testing.T) {
	db := newOperatorDB(t.TempDir(), nil)
	legacy := testOperatorSnapshot(t)
	legacy.China = nil
	data, err := json.Marshal(legacy)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(db.path, data, 0o600))

	loaded := newOperatorDB(filepath.Dir(db.path), nil)
	require.True(t, loaded.status().Ready)
	snapshot := loaded.snapshot.Load()
	require.Nil(t, snapshot.China)
	require.Equal(t, operatorMobile, snapshot.lookup(netip.MustParseAddr("36.128.0.1")))
	require.Equal(t, operatorUnicom, snapshot.lookup(netip.MustParseAddr("2408:8000::1")))
	require.Equal(t, operatorTelecom, snapshot.lookup(netip.MustParseAddr("114.80.0.1")))
	require.Empty(t, snapshot.lookup(netip.MustParseAddr("8.8.8.8")))
	require.Empty(t, snapshot.lookup(netip.MustParseAddr("2606:4700::1")))
}

func TestOperatorRefreshKeepsSnapshot(t *testing.T) {
	const (
		baseURL    = "https://gaoyifan.github.io/china-operator-ip/"
		unicomPath = "/china-operator-ip/unicom46.txt"
		chinaPath  = "/china-operator-ip/china46.txt"
	)
	var brokenPath string
	var requested []string
	client := &http.Client{Transport: operatorTransport(func(r *http.Request) (*http.Response, error) {
		requested = append(requested, r.URL.String())
		text := "36.128.0.0/24\n2409:8000::/32\n"
		if r.URL.Path == chinaPath {
			text = "39.96.0.0/16\n2400:3200::/32\n"
		}
		if r.URL.Path == brokenPath {
			text = "<html>error</html>"
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(text))}, nil
	})}
	db := newOperatorDB(t.TempDir(), client)
	require.NoError(t, db.refresh(context.Background()))
	require.ElementsMatch(t, []string{
		baseURL + "cmcc46.txt",
		baseURL + "unicom46.txt",
		baseURL + "chinanet46.txt",
		baseURL + "china46.txt",
	}, requested)
	previous := db.snapshot.Load()
	require.True(t, db.status().Ready)
	require.Equal(t, operatorOverseas, previous.lookup(netip.MustParseAddr("8.8.8.8")))
	require.Empty(t, previous.lookup(netip.MustParseAddr("39.96.0.1")))
	persisted, err := os.ReadFile(db.path)
	require.NoError(t, err)
	for _, path := range []string{unicomPath, chinaPath} {
		brokenPath = path
		require.ErrorContains(t, db.refresh(context.Background()), "invalid operator prefix")
		require.Same(t, previous, db.snapshot.Load())
		current, readErr := os.ReadFile(db.path)
		require.NoError(t, readErr)
		require.Equal(t, persisted, current)
	}
	loaded := newOperatorDB(filepath.Dir(db.path), client).snapshot.Load()
	require.Equal(t, previous.Lists, loaded.Lists)
	require.Equal(t, previous.China, loaded.China)
	require.Equal(t, operatorOverseas, loaded.lookup(netip.MustParseAddr("2606:4700::1")))
	require.Empty(t, loaded.lookup(netip.MustParseAddr("2400:3200::1")))
	for _, input := range []string{"", "0.0.0.0/0", "not a prefix", "::/0"} {
		_, err := readOperatorList(&http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(input))})
		require.Error(t, err)
	}
}

func TestOperatorRewriteHTTPIsolation(t *testing.T) {
	d, _ := newForTest(t, nil, nil)
	t.Cleanup(d.Close)
	d.conf.ConfModifier = &aghtest.ConfigModifier{OnApply: func(context.Context) {}}
	call := func(method string, handler http.HandlerFunc, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	for _, op := range []string{"", "cmcc", "unicom", "overseas"} {
		require.Equal(t, http.StatusOK, call(http.MethodPost, d.handleRewriteAdd, `{"domain":"example.org","answer":"1.1.1.1","operator":"`+op+`"}`).Code)
	}
	require.Equal(t, http.StatusBadRequest, call(http.MethodPost, d.handleRewriteAdd, `{"domain":"example.org","answer":"1.1.1.1","operator":"bad"}`).Code)
	require.Equal(t, http.StatusOK, call(http.MethodPut, d.handleRewriteUpdate, `{
		"target":{"domain":"example.org","answer":"1.1.1.1","operator":"overseas"},
		"update":{"domain":"example.org","answer":"2.2.2.2","operator":"overseas"}
	}`).Code)
	listed := call(http.MethodGet, d.handleRewriteList, "")
	require.Equal(t, http.StatusOK, listed.Code)
	require.JSONEq(t, `[
		{"domain":"example.org","answer":"1.1.1.1","enabled":true},
		{"domain":"example.org","answer":"1.1.1.1","enabled":true,"operator":"cmcc"},
		{"domain":"example.org","answer":"1.1.1.1","enabled":true,"operator":"unicom"},
		{"domain":"example.org","answer":"2.2.2.2","enabled":true,"operator":"overseas"}
	]`, listed.Body.String())
	require.Equal(t, http.StatusOK, call(http.MethodPost, d.handleRewriteDelete, `{"domain":"example.org","answer":"2.2.2.2","operator":"overseas"}`).Code)
	require.Len(t, d.conf.Rewrites, 3)
	for _, r := range d.conf.Rewrites {
		require.NotEqual(t, operatorOverseas, r.Operator)
	}
}

func TestOperatorUpdateHistory(t *testing.T) {
	dir := t.TempDir()
	var fail atomic.Bool
	client := &http.Client{Transport: operatorTransport(func(r *http.Request) (*http.Response, error) {
		status := 200
		if fail.Load() {
			status = 503
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("192.0.2.0/24"))}, nil
	})}
	d, _ := newForTest(t, &Config{DataDir: dir, HTTPClient: client, Rewrites: []*LegacyRewrite{{Domain: "example.org", Answer: "192.0.2.10", Operator: operatorMobile, Enabled: true}}}, nil)
	d.startOperatorDB()
	defer d.Close()
	status := d.operators.status
	require.Eventually(t, func() bool { return len(status().History) == 1 }, 3*time.Second, time.Millisecond)
	require.False(t, status().History[0].Manual)
	require.Empty(t, status().History[0].Error)
	old := d.operators.snapshot.Load()
	w := httptest.NewRecorder()
	d.handleOperatorInterval(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"interval_hours":12}`)))
	require.Equal(t, 204, w.Code)
	fail.Store(true)
	d.handleOperatorRefresh(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil))
	require.Eventually(t, func() bool { return len(status().History) == 2 }, 3*time.Second, time.Millisecond)
	saved := newOperatorDB(dir, client).status()
	require.Equal(t, 12, saved.Hours)
	require.True(t, saved.History[0].Manual)
	require.Contains(t, saved.History[0].Error, "503")
	require.Same(t, old, d.operators.snapshot.Load())
}
