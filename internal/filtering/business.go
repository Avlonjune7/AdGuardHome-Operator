package filtering

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/AdguardTeam/golibs/netutil"
	"github.com/google/renameio/v2/maybe"
)

// Business contains only transferable data. Filter identifiers and cache
// paths are always assigned locally.
type Business struct {
	Filtering bool              `json:"filtering_enabled"`
	Enabled   bool              `json:"rewrites_enabled"`
	Rewrites  []BusinessRewrite `json:"rewrites"`
	Rules     []string          `json:"user_rules"`
	Lists     []Subscription    `json:"subscriptions"`
	Overrides operatorOverrides `json:"overrides"`
	Snapshot  *operatorSnapshot `json:"operators"`
	Hours     int               `json:"interval_hours"`
}

type Subscription struct {
	URL     string `json:"url"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Allow   bool   `json:"allow"`
}

type BusinessRewrite struct {
	Domain   string   `json:"domain"`
	Answer   string   `json:"answer"`
	Operator Operator `json:"operator"`
	Enabled  bool     `json:"enabled"`
}

func (d *DNSFilter) Business() Business {
	var c Config
	d.WriteDiskConfig(&c)
	db := d.operators
	db.mu.Lock()
	defer db.mu.Unlock()
	b := Business{Filtering: c.FilteringEnabled, Enabled: c.RewritesEnabled, Rules: append([]string{}, c.UserRules...),
		Overrides: *db.overrides.Load(), Snapshot: db.snapshot.Load(), Hours: db.state.Hours}
	for _, r := range c.Rewrites {
		b.Rewrites = append(b.Rewrites, BusinessRewrite{r.Domain, r.Answer, r.Operator, r.Enabled})
	}
	for i, lists := range [][]FilterYAML{c.Filters, c.WhitelistFilters} {
		for _, l := range lists {
			b.Lists = append(b.Lists, Subscription{l.URL, l.Name, l.Enabled, i == 1})
		}
	}
	return b
}

func (d *DNSFilter) ValidateBusiness(ctx context.Context, b Business) error {
	if b.Hours < 1 || b.Hours > 720 || b.Overrides == nil {
		return errors.New("运营商周期或单 IP 规则无效")
	}
	for ip, op := range b.Overrides {
		if !ip.IsValid() || ip.Is4In6() || ip.Zone() != "" || !op.valid() {
			return errors.New("单 IP 规则无效")
		}
	}
	if s := b.Snapshot; s != nil {
		// An exported snapshot may still be serving queries. Build a private index.
		copy := *s
		if len(s.Lists) != len(operatorNames) || s.Updated.IsZero() || s.Updated.After(time.Now().Add(5*time.Minute)) || copy.prepare() != nil {
			return errors.New("运营商 IP 库无效")
		}
	}
	seen := map[string]bool{}
	for _, l := range b.Lists {
		u, err := url.Parse(l.URL)
		if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(l.URL, "?#@") || d.validateFilterURL(l.URL) != nil || sensitivePath(u.Path) {
			return errors.New("请移除本地文件、带凭据或参数的订阅，在目标机单独配置")
		}
		if seen[l.URL] {
			return errors.New("过滤订阅重复")
		}
		seen[l.URL] = true
	}
	for _, r := range b.Rewrites {
		if netutil.ValidateDomainName(strings.TrimPrefix(r.Domain, "*.")) != nil {
			return errors.New("重写域名无效")
		}
		if _, err := d.decodeRewrite(ctx, r); err != nil {
			return errors.New("重写的答案或运营商无效")
		}
	}
	return nil
}

func sensitivePath(path string) bool {
	for _, part := range strings.Split(strings.ToLower(path), "/") {
		if len(part) >= 32 && !strings.Contains(part, ".") || part == "token" || part == "password" || part == "apikey" || part == "secret" {
			return true
		}
	}
	return false
}

func (d *DNSFilter) decodeRewrite(ctx context.Context, r BusinessRewrite) (*LegacyRewrite, error) {
	rw := &LegacyRewrite{Domain: r.Domain, Answer: r.Answer, Operator: r.Operator, Enabled: r.Enabled}
	return rw, rw.normalize(ctx, d.logger)
}

// WithBusinessLock serializes the commit and its rollback with both background
// updaters. The HTTP registrar serializes mutations from administrators.
func (d *DNSFilter) WithBusinessLock(expected Business, fn func() error) error {
	if !d.refreshLock.TryLock() {
		return errors.New("过滤器正在更新，请稍后重试")
	}
	defer d.refreshLock.Unlock()
	db := d.operators
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.running || db.manual {
		return errors.New("运营商库正在更新，请稍后重试")
	}
	if expected.Snapshot != db.snapshot.Load() || db.state.Hours != expected.Hours {
		return errors.New("运营商库已变化，请重新预览")
	}
	return fn()
}

// ApplyBusiness runs with WithBusinessLock. The caller journals disk files and
// must invoke undo if a subsequent step fails.
func (d *DNSFilter) ApplyBusiness(ctx context.Context, b Business) (undo func() error, err error) {
	db := d.operators
	var prev Config
	d.WriteDiskConfig(&prev)
	priorSnapshot, priorOverrides, priorHours := db.snapshot.Load(), db.overrides.Load(), db.state.Hours
	next := prev
	next.Filters = nil
	next.WhitelistFilters = nil
	next.Rewrites = nil
	next.UserRules = b.Rules
	next.FilteringEnabled = b.Filtering
	next.RewritesEnabled = b.Enabled
	for _, r := range b.Rewrites {
		rw, e := d.decodeRewrite(ctx, r)
		if e != nil {
			return nil, e
		}
		next.Rewrites = append(next.Rewrites, rw)
	}
	if b.Snapshot != nil && b.Snapshot != priorSnapshot {
		if err = b.Snapshot.prepare(); err != nil {
			return nil, err
		}
	}
	// Existing caches are reused by URL only. A new list cannot overwrite a
	// previous file that might be needed for rollback.
	var created []string
	clean := func() {
		for _, path := range created {
			_ = os.Remove(path)
		}
	}
	defer func() {
		if err != nil && undo == nil {
			clean()
		}
	}()
	for _, l := range b.Lists {
		flt := FilterYAML{Name: l.Name, URL: l.URL, Enabled: l.Enabled, white: l.Allow}
		old := prev.Filters
		if l.Allow {
			old = prev.WhitelistFilters
		}
		for _, existing := range old {
			if existing.URL == l.URL && (!l.Enabled || existing.Enabled && !existing.LastUpdated.IsZero()) {
				flt = existing
				flt.Name = l.Name
				flt.Enabled = l.Enabled
				break
			}
		}
		if flt.ID == 0 {
			for {
				flt.ID = d.idGen.next()
				_, statErr := os.Lstat(flt.Path(next.DataDir))
				if errors.Is(statErr, os.ErrNotExist) {
					break
				}
				if statErr != nil {
					return nil, statErr
				}
			}
			if flt.Enabled {
				created = append(created, flt.Path(next.DataDir))
				if _, e := d.update(&flt); e != nil {
					return nil, errors.New("下载过滤订阅失败，请检查目标机网络")
				}
			}
		}
		if l.Allow {
			next.WhitelistFilters = append(next.WhitelistFilters, flt)
		} else {
			next.Filters = append(next.Filters, flt)
		}
	}
	undo = func() error {
		db.snapshot.Store(priorSnapshot)
		db.overrides.Store(priorOverrides)
		db.state.Hours = priorHours
		e := d.applyBusinessFilters(ctx, &prev)
		clean()
		return e
	}
	if b.Snapshot != nil && b.Snapshot != priorSnapshot {
		if err = writeBusinessFile(db.path, b.Snapshot); err != nil {
			return undo, err
		}
		db.snapshot.Store(b.Snapshot)
	}
	if err = writeBusinessFile(db.overridesPath(), b.Overrides); err != nil {
		return undo, err
	}
	db.overrides.Store(&b.Overrides)
	db.state.Hours = b.Hours
	if err = db.saveState(db.state); err != nil {
		return undo, err
	}
	d.wakeOperatorDB()
	return undo, d.applyBusinessFilters(ctx, &next)
}

func writeBusinessFile(path string, v any) error {
	buf, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return maybe.WriteFile(path, buf, 0600)
}

func (d *DNSFilter) applyBusinessFilters(ctx context.Context, src *Config) error {
	d.confMu.Lock()
	defer d.confMu.Unlock()
	c := d.conf
	c.filtersMu.Lock()
	defer c.filtersMu.Unlock()
	d.filtersInitializerLock.Lock()
	defer d.filtersInitializerLock.Unlock()
	d.filtersGeneration++
	c.Rewrites, c.RewritesEnabled = src.Rewrites, src.RewritesEnabled
	c.Filters, c.WhitelistFilters, c.UserRules = src.Filters, src.WhitelistFilters, src.UserRules
	c.FilteringEnabled = src.FilteringEnabled
	if err := d.applyFiltersLocked(ctx, false); err != nil {
		return fmt.Errorf("应用过滤器失败: %w", err)
	}
	return nil
}
