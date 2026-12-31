package home

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/filtering"
	"github.com/miekg/dns"
	"github.com/quic-go/quic-go/http3"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestDoHBusinessJournal(t *testing.T) {
	dir := t.TempDir()
	j := newMigrationJournal(filepath.Join(dir, "test.yaml"), dir)
	require.NoError(t, os.WriteFile(j.files[0], []byte("before"), 0600))
	require.NoError(t, j.begin())
	require.Error(t, j.begin())
	for _, path := range j.files {
		require.NoError(t, os.WriteFile(path, []byte("after"), 0600))
	}
	require.NoError(t, j.recover())
	require.NoError(t, j.recover())
	b, e := os.ReadFile(j.files[0])
	require.NoError(t, e)
	require.Equal(t, "before", string(b))
	for _, path := range j.files[1:] {
		require.NoFileExists(t, path)
	}
}

func TestDoHBusinessFormat(t *testing.T) {
	b := businessConfig{}
	b.Filters.Rules = []string{"||one.example^"}
	p := businessPackage{Version: 1, Business: b, Checksum: digest(b)}
	data, e := json.Marshal(p)
	require.NoError(t, e)
	_, e = unpackBusiness(bytes.NewReader(data))
	require.NoError(t, e)
	for _, bad := range []string{string(data) + "{}", strings.Replace(string(data), "one", "two", 1), strings.Replace(string(data), `"version":1`, `"version":2`, 1), `{"version":1,"tls":{}}`, "dns: {}"} {
		_, e = unpackBusiness(strings.NewReader(bad))
		require.Error(t, e)
	}
	next := businessConfig{Filters: filtering.Business{Rules: []string{"||two.example^"}}}
	preview := previewBusiness(b, next)
	require.Len(t, preview.Added, 1)
	require.Len(t, preview.Removed, 1)
	pending := pendingMigration{token: preview.Token, login: "test", expires: time.Now().Add(time.Minute), target: digest(b)}
	require.True(t, pending.valid("test", preview.Token, b))
	require.False(t, pending.valid("other", preview.Token, b))
	require.False(t, pending.valid("test", preview.Token, next))
	pending.expires = time.Now().Add(-time.Second)
	require.False(t, pending.valid("test", preview.Token, b))
}

func TestDoHBusinessIsolation(t *testing.T) {
	mux := dohOnlyHandler(config.HTTPConfig.DoH.effectiveRoutes(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ClientID", r.PathValue("ClientID"))
		w.WriteHeader(204)
	}))
	for _, path := range []string{"/", "/login.html", "/control/status", "/control/migration/export", "/api/version", "/install.html", "/assets/login.js"} {
		r := httptest.NewRequest("GET", path, nil)
		r.SetBasicAuth("user", "password")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		require.Equal(t, 404, w.Code)
	}
	for _, method := range []string{"GET", "POST"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/dns-query/node", nil))
		require.Equal(t, "node", w.Header().Get("ClientID"))
	}
	require.Error(t, (&tlsConfigSettings{HTTPSDoHOnly: true, ForceHTTPS: true}).validateSeparation())
}

func TestACMEPublishRollback(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("atomic directory symlinks require Unix")
	}
	a, b, key := rotationPair(t, "192.0.2.20")
	m := &acmeManager{dir: t.TempDir(), reload: func(context.Context, string) error { return nil }}
	require.NoError(t, m.publish(t.Context(), "192.0.2.20", a, key))
	m.reload = func(context.Context, string) error { return errors.New("synthetic reload failure") }
	require.Error(t, m.publish(t.Context(), "192.0.2.20", b, key))
	path, _ := m.paths("192.0.2.20")
	data, e := os.ReadFile(path)
	require.NoError(t, e)
	require.Equal(t, a, data)
}

type testBusinessNode struct {
	dir, user              string
	admin, secure, dnsPort int
	client                 *http.Client
	cmd                    *exec.Cmd
	log                    *os.File
}

func testPort(t *testing.T) int {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, e)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func (n *testBusinessNode) stop(t *testing.T) {
	if n.cmd == nil {
		return
	}
	_ = n.cmd.Process.Signal(os.Interrupt)
	_ = n.cmd.Wait()
	_ = n.log.Close()
	n.cmd = nil
}

func (n *testBusinessNode) start(t *testing.T) {
	path := filepath.Join(n.dir, "run.log")
	var err error
	n.log, err = os.Create(path)
	require.NoError(t, err)
	n.cmd = exec.CommandContext(t.Context(), os.Getenv("AGH_TEST_BINARY"), "-w", n.dir, "--no-check-update")
	n.cmd.Stderr = n.log
	n.cmd.Stdout = n.log
	require.NoError(t, n.cmd.Start())
	t.Cleanup(func() {
		n.stop(t)
		if t.Failed() {
			b, _ := os.ReadFile(path)
			t.Log(string(b[max(0, len(b)-2400):]))
		}
	})
	for range 100 {
		conn, e := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", n.secure), time.Second/10)
		if e == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(time.Second / 20)
	}
	t.Fatal("node startup failed")
}

func testNode(t *testing.T, user string, port int, host string) *testBusinessNode {
	n := &testBusinessNode{dir: t.TempDir(), user: user, admin: testPort(t), secure: testPort(t), dnsPort: testPort(t)}
	cert, _, key := rotationPair(t, "127.0.0.1")
	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM(cert))
	n.client = &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	put := func(name string, b []byte) { require.NoError(t, os.WriteFile(filepath.Join(n.dir, name), b, 0600)) }
	put("cert.pem", cert)
	put("key.pem", key)
	require.NoError(t, os.Mkdir(filepath.Join(n.dir, "data"), 0700))
	put("data/operators.json", []byte(fmt.Sprintf(`{"updated":%q,"lists":{"cmcc":["9.9.9.0/24"],"unicom":["1.1.1.0/24"],"chinanet":["8.8.4.0/24"]},"china":["8.8.4.0/24"]}`, time.Now().UTC().Format(time.RFC3339))))
	if user == "source" {
		put("data/operator-overrides.json", []byte(`{"127.0.0.1":"cmcc","127.0.0.2":"unicom","127.0.0.3":"chinanet","127.0.0.4":"overseas","127.0.0.5":""}`))
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(user+"-secret"), bcrypt.MinCost)
	require.NoError(t, err)
	put("AdGuardHome.yaml", []byte(fmt.Sprintf(`schema_version: 34
http:
  address: 127.0.0.1:%d
users:
  - name: %s
    password: %s
dns:
  bind_hosts: [127.0.0.1]
  port: %d
  upstream_dns: ['127.0.0.1:%d']
  bootstrap_dns: ['127.0.0.1:%d']
  use_private_ptr_resolvers: false
  serve_http3: true
  trusted_proxies: []
  ratelimit: 0
tls:
  enabled: true
  server_name: 127.0.0.1
  port_https: %d
  https_doh_only: true
  port_dns_over_tls: 0
  port_dns_over_quic: 0
  certificate_path: %s/cert.pem
  private_key_path: %s/key.pem
filters: []
user_rules: ['||%s.invalid^']
filtering:
  filters_update_interval: 0
  rewrites:
    - domain: %s
      answer: 192.0.2.1
      enabled: true
    - domain: %s
      answer: 192.0.2.2
      operator: cmcc
      enabled: true
    - domain: %[11]s
      answer: 192.0.2.3
      operator: unicom
      enabled: true
    - domain: %[11]s
      answer: 192.0.2.4
      operator: chinanet
      enabled: true
    - domain: %[11]s
      answer: 192.0.2.5
      operator: overseas
      enabled: true
`, n.admin, user, hash, n.dnsPort, port, port, n.secure, n.dir, n.dir, user, host, host)))
	n.start(t)
	return n
}

func (n *testBusinessNode) request(t *testing.T, method, path string, secure, auth bool, body []byte, want int) []byte {
	t.Helper()
	base := fmt.Sprintf("http://127.0.0.1:%d", n.admin)
	if secure {
		base = fmt.Sprintf("https://127.0.0.1:%d", n.secure)
	}
	req, e := http.NewRequest(method, base+path, bytes.NewReader(body))
	require.NoError(t, e)
	if auth {
		req.SetBasicAuth(n.user, n.user+"-secret")
	}
	if len(body) > 0 {
		typ := "application/json"
		if secure {
			typ = "application/dns-message"
		}
		req.Header.Set("Content-Type", typ)
	}
	req.Header.Set("X-Forwarded-For", "8.8.4.1")
	res, e := n.client.Do(req)
	require.NoError(t, e)
	defer res.Body.Close()
	data, e := io.ReadAll(res.Body)
	require.NoError(t, e)
	require.Equal(t, want, res.StatusCode, "%s: %s", path, data)
	return data
}

func (n *testBusinessNode) checkDNS(t *testing.T) {
	t.Helper()
	q := new(dns.Msg).SetQuestion("demo.example.", dns.TypeA)
	check := func(ans *dns.Msg) {
		require.Len(t, ans.Answer, 1)
		require.Contains(t, ans.Answer[0].String(), "192.0.2.2")
	}
	for _, network := range []string{"udp", "tcp"} {
		ans, _, err := (&dns.Client{Net: network}).Exchange(q, fmt.Sprintf("127.0.0.1:%d", n.dnsPort))
		require.NoError(t, err)
		check(ans)
	}
	for i, want := range []string{"192.0.2.3", "192.0.2.4", "192.0.2.5", "192.0.2.1"} {
		client := &dns.Client{Net: "udp", Dialer: &net.Dialer{LocalAddr: &net.UDPAddr{IP: net.IPv4(127, 0, 0, byte(i+2))}}}
		ans, _, err := client.Exchange(q, fmt.Sprintf("127.0.0.1:%d", n.dnsPort))
		require.NoError(t, err)
		require.Len(t, ans.Answer, 1)
		require.Contains(t, ans.Answer[0].String(), want)
	}
	wire, e := q.Pack()
	require.NoError(t, e)
	for _, path := range []string{"/ai", "/dns-query", "/dns-query/node"} {
		for _, body := range [][]byte{n.request(t, "GET", path+"?dns="+base64.RawURLEncoding.EncodeToString(wire), true, false, nil, 200), n.request(t, "POST", path, true, false, wire, 200)} {
			ans := new(dns.Msg)
			require.NoError(t, ans.Unpack(body))
			check(ans)
		}
	}
}

func (n *testBusinessNode) checkHTTP3(t *testing.T) {
	t.Helper()
	transport := &http3.Transport{TLSClientConfig: n.client.Transport.(*http.Transport).TLSClientConfig.Clone()}
	defer transport.Close()
	node := *n
	node.client = &http.Client{Transport: transport, Timeout: 5 * time.Second}
	node.request(t, "GET", "/control/status", true, true, nil, 404)
	wire, err := new(dns.Msg).SetQuestion("demo.example.", dns.TypeA).Pack()
	require.NoError(t, err)
	resp := node.request(t, "POST", "/ai", true, false, wire, 200)
	ans := new(dns.Msg)
	require.NoError(t, ans.Unpack(resp))
	require.Len(t, ans.Answer, 1)
	require.Contains(t, ans.Answer[0].String(), "192.0.2.2")
}

// Set AGH_TEST_BINARY to the absolute path of a fresh Linux build. Neither
// upstream queries nor configuration changes touch an existing installation.
func TestDoHBusinessNodes(t *testing.T) {
	if os.Getenv("AGH_TEST_BINARY") == "" {
		t.Skip("set AGH_TEST_BINARY for the two-node test")
	}
	ln, e := net.ListenPacket("udp4", "127.0.0.1:0")
	require.NoError(t, e)
	upstream := &dns.Server{PacketConn: ln, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		a := new(dns.Msg).SetReply(q)
		rr, _ := dns.NewRR(q.Question[0].Name + " 30 IN A 192.0.2.8")
		a.Answer = []dns.RR{rr}
		_ = w.WriteMsg(a)
	})}
	go func() { _ = upstream.ActivateAndServe() }()
	t.Cleanup(func() { _ = upstream.Shutdown() })
	a := testNode(t, "source", ln.LocalAddr().(*net.UDPAddr).Port, "demo.example")
	b := testNode(t, "target", testPort(t), "old.example")
	const base = "/control/migration/"
	post := func(node *testBusinessNode, path string, body []byte, status int) []byte {
		return node.request(t, "POST", base+path, false, true, body, status)
	}
	a.request(t, "POST", base+"export", false, false, nil, 401)
	b.request(t, "GET", "/login.html", true, true, nil, 404)
	b.request(t, "POST", base+"export", true, true, nil, 404)
	a.checkDNS(t)
	data := post(a, "export", nil, 200)
	require.NotContains(t, string(data), a.dir)
	require.NotContains(t, string(data), "password")
	old := post(b, "export", nil, 200)
	preview := func(data []byte) []byte {
		var p migrationPreview
		require.NoError(t, json.Unmarshal(post(b, "preview", data, 200), &p))
		require.NotEmpty(t, p.Token)
		token, _ := json.Marshal(map[string]string{"token": p.Token})
		return token
	}
	post(b, "preview", []byte("invalid"), 422)
	token := preview(data)
	require.JSONEq(t, string(old), string(post(b, "export", nil, 200)))
	// A stale preview cannot overwrite changes by another tab.
	b.request(t, "POST", "/control/rewrite/operator/interval", false, true, []byte(`{"interval_hours":12}`), 204)
	post(b, "apply", token, 409)
	token = preview(data)
	post(b, "apply", token, 204)
	post(b, "apply", token, 409)
	b.checkDNS(t)
	post(b, "apply", preview(data), 204)
	// A dead upstream must leave the destination configuration intact.
	post(b, "apply", preview(old), 409)
	b.checkDNS(t)
	require.JSONEq(t, string(data), string(post(b, "export", nil, 200)))
	b.stop(t)
	// Simulate termination after a partial disk write. The next startup
	// must recover the journal before attempting to parse the YAML.
	j := newMigrationJournal(filepath.Join(b.dir, "AdGuardHome.yaml"), filepath.Join(b.dir, "data"))
	require.NoError(t, j.begin())
	require.NoError(t, os.WriteFile(j.files[0], []byte("broken: ["), 0600))
	require.NoError(t, os.Remove(j.files[2]))
	b.start(t)
	require.NoFileExists(t, j.pending)
	b.checkHTTP3(t)
	b.checkDNS(t)
	require.JSONEq(t, string(data), string(post(b, "export", nil, 200)))

	const tlsPath = "/control/tls/"
	var settings map[string]any
	require.NoError(t, json.Unmarshal(b.request(t, "GET", tlsPath+"status", false, true, nil, 200), &settings))
	require.Equal(t, true, settings["https_doh_only"])
	save := func(status int) {
		body, err := json.Marshal(settings)
		require.NoError(t, err)
		b.request(t, "POST", tlsPath+"configure", false, true, body, status)
	}
	settings["force_https"] = true
	save(400)
	settings["force_https"] = false
	delete(settings, "https_doh_only")
	save(200)
	checkLogin := func(want int) {
		require.Eventually(t, func() bool {
			b.client.CloseIdleConnections()
			res, err := b.client.Get(fmt.Sprintf("https://127.0.0.1:%d/login.html", b.secure))
			if err != nil {
				return false
			}
			defer res.Body.Close()
			return res.StatusCode == want
		}, 5*time.Second, 100*time.Millisecond)
	}
	checkLogin(404)
	for _, only := range []bool{false, true} {
		settings["https_doh_only"] = only
		save(200)
		if only {
			checkLogin(404)
		} else {
			checkLogin(200)
		}
	}
	b.checkDNS(t)

	// Only confirmation may fetch a subscription. Failed downloads leave
	// existing rules and downloaded data usable.
	var hits atomic.Int32
	lists := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/good.txt" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, "||blocked.example^\n")
	}))
	defer lists.Close()
	var pkg businessPackage
	require.NoError(t, json.Unmarshal(data, &pkg))
	pack := func() []byte {
		pkg.Checksum = digest(pkg.Business)
		payload, err := json.Marshal(pkg)
		require.NoError(t, err)
		return payload
	}
	pkg.Business.Filters.Lists = []filtering.Subscription{{Name: "local", URL: lists.URL + "/good.txt", Enabled: true}}
	tok := preview(pack())
	require.Zero(t, hits.Load())
	post(b, "apply", tok, 204)
	require.EqualValues(t, 1, hits.Load())
	withList := post(b, "export", nil, 200)
	require.JSONEq(t, string(pack()), string(withList))
	pkg.Business.Filters.Lists[0].URL = lists.URL + "/bad.txt"
	post(b, "apply", preview(pack()), 409)
	require.EqualValues(t, 2, hits.Load())
	require.JSONEq(t, string(withList), string(post(b, "export", nil, 200)))
	for _, bad := range []string{"https://name:pass@example.org/filter.txt", lists.URL + "/a?token=x", "/etc/example", "https://example.org/token/value"} {
		pkg.Business.Filters.Lists[0].URL = bad
		post(b, "preview", pack(), 422)
	}
	pkg.Business.Filters.Lists = nil
	for _, bad := range []string{"https://user:pass@example.org/dns-query", "sdns://notportable", "https://example.org/dns-query?key=value"} {
		pkg.Business.DNS.Upstreams = []string{bad}
		post(b, "preview", pack(), 422)
	}
}

func TestACMEPortAfterInstall(t *testing.T) {
	web := &webAPI{conf: &webAPIConfig{}}
	m := &acmeManager{uses80: web.httpUses80.Load}
	busy := func(network, addr string) (net.Listener, error) {
		require.Equal(t, "tcp", network)
		require.Equal(t, ":80", addr)
		return nil, errors.New("in use")
	}
	for _, port := range []uint16{3000, 80, 3000, 8080} {
		web.setHTTPAddress(netip.AddrPortFrom(netip.IPv4Unspecified(), port))
		ln, err := m.challengeListener(busy)
		require.Nil(t, ln)
		if port == 80 {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, "TCP 80")
		}
	}
	ln, err := m.challengeListener(func(string, string) (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:0") })
	require.NoError(t, err)
	require.NoError(t, ln.Close())
}

func TestACMEDownloadRetries(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("POSIX shell")
	}
	_, script, ok := strings.Cut(string(acmeScript), "# AdGuard Home: a finalized order can briefly return 404 on download.")
	require.True(t, ok)
	script, _, ok = strings.Cut(script, "if ! _contains")
	require.True(t, ok)
	for _, tc := range []struct{ code, after, want string }{{"404", "2", "2 5 "}, {"404", "9", "2 5 10 20 "}, {"403", "1", ""}} {
		body := `set -eu
code=$1
after=$2
Le_LinkCert=test-order
n=0
_sleep() { printf '%s ' "$1"; }
_send_signed_request() {
  [ "$1" = test-order ] || exit 1
  n=$((n+1))
  if [ "$n" = "$after" ]; then code=200; fi
  return 0
}
` + script
		out, err := exec.Command("/bin/sh", "-c", body, "test", tc.code, tc.after).CombinedOutput()
		require.NoError(t, err, string(out))
		require.Equal(t, tc.want, string(out))
	}
}
