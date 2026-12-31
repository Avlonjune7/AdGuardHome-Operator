package dnsforward

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// BusinessDNS is a positive list. Listener, resolver file, client and proxy
// policy stay with the destination.
type BusinessDNS struct {
	Upstreams    []string     `json:"upstream_dns"`
	Bootstrap    []string     `json:"bootstrap_dns"`
	Fallback     []string     `json:"fallback_dns"`
	Mode         UpstreamMode `json:"upstream_mode"`
	CacheEnabled bool         `json:"cache_enabled"`
	CacheSize    uint32       `json:"cache_size"`
	MinTTL       uint32       `json:"cache_ttl_min"`
	MaxTTL       uint32       `json:"cache_ttl_max"`
	Optimistic   bool         `json:"cache_optimistic"`
	DNSSEC       bool         `json:"dnssec_enabled"`
	DisableIPv6  bool         `json:"disable_ipv6"`
}

func (c *Config) Business() BusinessDNS {
	// YAML round-trips nil lists as empty sequences. Normalize for repeatable checksums.
	return BusinessDNS{Upstreams: append([]string{}, c.UpstreamDNS...), Bootstrap: append([]string{}, c.BootstrapDNS...), Fallback: append([]string{}, c.FallbackDNS...), Mode: c.UpstreamMode,
		CacheEnabled: c.CacheEnabled, CacheSize: c.CacheSize, MinTTL: c.CacheMinTTL, MaxTTL: c.CacheMaxTTL,
		Optimistic: c.CacheOptimistic, DNSSEC: c.EnableDNSSEC, DisableIPv6: c.AAAADisabled}
}

func (c *Config) SetBusiness(b BusinessDNS) {
	c.UpstreamDNS, c.BootstrapDNS, c.FallbackDNS, c.UpstreamMode = b.Upstreams, b.Bootstrap, b.Fallback, b.Mode
	c.CacheEnabled, c.CacheSize, c.CacheMinTTL, c.CacheMaxTTL = b.CacheEnabled, b.CacheSize, b.MinTTL, b.MaxTTL
	c.CacheOptimistic, c.EnableDNSSEC, c.AAAADisabled = b.Optimistic, b.DNSSEC, b.DisableIPv6
}

func (s *Server) ValidateBusiness(ctx context.Context, b BusinessDNS) error {
	for _, list := range [][]string{b.Upstreams, b.Bootstrap, b.Fallback} {
		for _, line := range list {
			addr := strings.TrimSpace(line)
			if strings.HasPrefix(addr, "[/") {
				_, addr, _ = strings.Cut(addr, "/]")
				addr = strings.TrimSpace(addr)
			}
			if addr == "" || strings.ContainsAny(line, "@?#\r\n") || strings.HasPrefix(strings.ToLower(addr), "sdns://") {
				return errors.New("请先移除上游中的凭据、注释、参数或不透明 DNS Stamp，再在目标机单独配置")
			}
			if strings.Contains(addr, "://") {
				u, err := url.Parse(addr)
				if err != nil || u.User != nil || (u.Path != "" && u.Path != "/" && u.Path != "/dns-query" && u.Path != "/ai") {
					return errors.New("上游含非标准路径，请在目标机单独配置")
				}
			}
		}
	}
	if len(b.Upstreams) == 0 || b.CacheSize > 1<<30 {
		return errors.New("请检查上游和缓存大小（迁移上限 1 GiB）")
	}
	mode := jsonUpstreamMode(b.Mode)
	req := jsonDNSConfig{Upstreams: &b.Upstreams, Bootstraps: &b.Bootstrap, Fallbacks: &b.Fallback, UpstreamMode: &mode,
		CacheEnabled: &b.CacheEnabled, CacheSize: &b.CacheSize, CacheMinTTL: &b.MinTTL, CacheMaxTTL: &b.MaxTTL}
	s.serverLock.RLock()
	defer s.serverLock.RUnlock()
	own, err := s.conf.ourAddrsSet(ctx, s.logger)
	if err != nil {
		return err
	}
	if req.validate(ctx, s.logger, own, s.sysResolvers, s.privateNets, s.conf.CacheSize) != nil {
		return errors.New("上游、引导 DNS、解析模式或缓存参数无效")
	}
	return nil
}
