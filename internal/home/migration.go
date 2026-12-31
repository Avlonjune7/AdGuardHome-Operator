package home

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/dnsforward"
	"github.com/AdguardTeam/AdGuardHome/internal/filtering"
)

type businessConfig struct {
	DNS     dnsforward.BusinessDNS `json:"dns"`
	Filters filtering.Business     `json:"filters"`
}

type businessPackage struct {
	Version  int            `json:"version"`
	Business businessConfig `json:"business"`
	Checksum string         `json:"sha256"`
}

func digest(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func currentBusiness() (b businessConfig, err error) {
	var dns dnsforward.Config
	globalContext.dnsServer.WriteDiskConfig(&dns)
	if dns.UpstreamDNSFileName != "" {
		return b, errors.New("此节点使用外部上游文件，请先改为面板配置")
	}
	return businessConfig{DNS: dns.Business(), Filters: globalContext.filters.Business()}, nil
}

func (b businessConfig) validate(ctx context.Context) error {
	if err := globalContext.dnsServer.ValidateBusiness(ctx, b.DNS); err != nil {
		return err
	}
	return globalContext.filters.ValidateBusiness(ctx, b.Filters)
}

func readMigration(r io.Reader, dst any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("文件无效、含未知字段或超过 16 MiB，请使用新版业务配置包")
	}
	return nil
}

func unpackBusiness(r io.Reader) (b businessConfig, err error) {
	var p businessPackage
	if err = readMigration(r, &p); err != nil {
		return b, err
	}
	if p.Version != 1 || p.Checksum == "" || p.Checksum != digest(p.Business) {
		return b, errors.New("不支持的格式版本或文件校验失败")
	}
	return p.Business, nil
}

type migrationPreview struct {
	Token     string   `json:"token"`
	Added     []string `json:"added"`
	Removed   []string `json:"removed"`
	Changed   []string `json:"changed"`
	Skipped   []string `json:"skipped"`
	Conflicts []string `json:"conflicts"`
}

// Group multiple answers of the same domain and operator together. Keep
// differences visible without returning all prefixes of the operator DB.
func businessRows(b businessConfig) map[string]string {
	f := b.Filters
	m := map[string]string{
		"DNS 上游": digest(b.DNS.Upstreams), "引导 DNS": digest(b.DNS.Bootstrap), "备用 DNS": digest(b.DNS.Fallback),
		"运营商更新周期": fmt.Sprint(f.Hours), "过滤开关": fmt.Sprint(f.Filtering), "重写开关": fmt.Sprint(f.Enabled),
	}
	dns := b.DNS
	dns.Upstreams, dns.Bootstrap, dns.Fallback = nil, nil, nil
	m["解析模式、缓存与 DNS 选项"] = digest(dns)
	if f.Snapshot != nil {
		m["运营商 IP 库"] = digest(f.Snapshot)
	}
	answers := map[string][]string{}
	for _, r := range f.Rewrites {
		key := "重写 " + r.Domain + " " + string(r.Operator)
		answer := r.Answer
		if !r.Enabled {
			answer += "（已停用）"
		}
		answers[key] = append(answers[key], answer)
	}
	for key, entries := range answers {
		m[key] = strings.Join(entries, "、")
	}
	for _, s := range f.Lists {
		m["订阅 "+s.URL] = digest(s)
	}
	counts := map[string]int{}
	for _, s := range f.Rules {
		counts[s]++
		m["过滤规则 "+s] = fmt.Sprint(counts[s])
	}
	for ip, op := range f.Overrides {
		line := string(op)
		if line == "" {
			line = "强制默认"
		}
		m["单 IP "+ip.String()] = line
	}
	return m
}

func previewBusiness(old, next businessConfig) (p migrationPreview) {
	p.Token = rand.Text()
	a, b := businessRows(old), businessRows(next)
	if next.Filters.Snapshot == nil {
		delete(a, "运营商 IP 库")
		p.Skipped = append(p.Skipped, "源节点没有 IP 库快照，保留目标机的库")
	}
	for k, v := range a {
		showValues := strings.HasPrefix(k, "重写 ") || strings.HasPrefix(k, "单 IP ")
		if nv, ok := b[k]; !ok {
			if showValues {
				k = strings.TrimSpace(k) + " · " + v
			}
			p.Removed = append(p.Removed, k)
		} else if nv != v {
			if showValues {
				k = strings.TrimSpace(k) + " · " + v + " → " + nv
			} else if k == "运营商更新周期" {
				k += "（小时） " + v + " → " + nv
			}
			p.Changed = append(p.Changed, k)
		}
	}
	for k, v := range b {
		if _, ok := a[k]; !ok {
			if strings.HasPrefix(k, "重写 ") || strings.HasPrefix(k, "单 IP ") {
				k = strings.TrimSpace(k) + " · " + v
			}
			p.Added = append(p.Added, k)
		}
	}
	if len(p.Added)+len(p.Removed)+len(p.Changed) == 0 {
		if next.Filters.Snapshot == nil {
			old.Filters.Snapshot = nil
		}
		if digest(old) != digest(next) {
			p.Changed = append(p.Changed, "规则或订阅顺序")
		}
	}
	slices.Sort(p.Removed)
	slices.Sort(p.Changed)
	slices.Sort(p.Added)
	return p
}

// Only one outstanding preview is kept per instance. All three endpoints
// are POSTs serialized by web.ensure's controlLock.
type pendingMigration struct {
	login   string
	token   string
	target  string
	expires time.Time
	next    businessConfig
}

func (p *pendingMigration) valid(login, token string, current businessConfig) bool {
	return token != "" && token == p.token && p.login == login &&
		time.Now().Before(p.expires) && p.target == digest(current)
}

func (web *webAPI) registerMigration() {
	var pending pendingMigration
	for _, action := range []string{"export", "preview", "apply"} {
		web.httpReg.Register(http.MethodPost, "/control/migration/"+action, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			ctx := r.Context()
			user, ok := webUserFromContext(ctx)
			if !ok || user == nil {
				http.Error(w, "请使用管理员账号登录", http.StatusUnauthorized)
				return
			}
			old, err := currentBusiness()
			if err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			switch action {
			case "export":
				if err = old.validate(ctx); err != nil {
					http.Error(w, err.Error(), 422)
					return
				}
				data, err := json.Marshal(businessPackage{Version: 1, Business: old, Checksum: digest(old)})
				if err != nil || len(data) > 16<<20 {
					http.Error(w, "业务包超过 16 MiB 或编码失败", 422)
					return
				}
				w.Header().Set("Content-Disposition", "attachment; filename=adguard-business.json")
				_, _ = w.Write(data)
			case "preview":
				pending = pendingMigration{}
				next, err := unpackBusiness(r.Body)
				if err == nil {
					err = next.validate(ctx)
				}
				if err != nil {
					http.Error(w, err.Error(), 422)
					return
				}
				if err = old.validate(ctx); err != nil {
					_ = json.NewEncoder(w).Encode(migrationPreview{Conflicts: []string{"目标机存在不可覆盖的业务配置：" + err.Error()}})
					return
				}
				preview := previewBusiness(old, next)
				if next.Filters.Snapshot == nil {
					next.Filters.Snapshot = old.Filters.Snapshot
				}
				pending = pendingMigration{login: string(user.Login), token: preview.Token, target: digest(old), expires: time.Now().Add(10 * time.Minute), next: next}
				_ = json.NewEncoder(w).Encode(preview)
			case "apply":
				var req struct {
					Token string `json:"token"`
				}
				if readMigration(r.Body, &req) != nil || !pending.valid(string(user.Login), req.Token, old) {
					http.Error(w, "预览已过期或目标配置已变化，请重新预览", 409)
					return
				}
				next := pending.next
				pending = pendingMigration{}
				if digest(old) != digest(next) {
					err = globalContext.filters.WithBusinessLock(old.Filters, func() error { return web.commitMigration(context.WithoutCancel(ctx), next) })
					if err != nil {
						web.logger.ErrorContext(ctx, "importing business configuration", "err", err)
						http.Error(w, err.Error(), 409)
						return
					}
				}
				w.WriteHeader(http.StatusNoContent)
			}
		})
	}
}

func (web *webAPI) commitMigration(ctx context.Context, next businessConfig) error {
	dir := web.conf.workDir
	j := newMigrationJournal(configFilePath(ctx, web.logger, dir, web.conf.confPath), filepath.Join(dir, dataDir))
	if err := j.begin(); err != nil {
		return errors.New("无法创建本机回退副本，请检查权限和剩余空间")
	}
	var before dnsforward.Config
	server := globalContext.dnsServer
	server.WriteDiskConfig(&before)
	undo, err := globalContext.filters.ApplyBusiness(ctx, next.Filters)
	restart := err == nil && !reflect.DeepEqual(before.Business(), next.DNS)
	if restart {
		after := before
		after.SetBusiness(next.DNS)
		err = web.applyBusinessDNS(ctx, after)
		if err == nil {
			probe, cancel := context.WithTimeout(ctx, 10*time.Second)
			ips, e := server.Resolve(probe, "ip4", "example.org")
			cancel()
			if e != nil || len(ips) == 0 {
				err = errors.New("上游解析检查失败")
			}
		}
	}
	if err == nil {
		err = config.write(ctx, web.logger, web.tlsManager, web.auth, dir, web.conf.confPath)
	}
	if err == nil {
		err = os.Remove(j.pending)
	}
	if err == nil {
		return nil
	}
	web.logger.ErrorContext(ctx, "rolling back business import", "err", err)
	var rollback error
	if undo != nil {
		rollback = undo()
	}
	if restart {
		rollback = errors.Join(rollback, web.applyBusinessDNS(ctx, before))
		// config.write may have already updated the next TLS restart's DNS settings.
		config.Lock()
		config.DNS.Config = before
		config.Unlock()
	}
	rollback = errors.Join(rollback, j.recover())
	if rollback != nil {
		web.logger.ErrorContext(ctx, "restoring business configuration", "err", rollback)
		return errors.New("回退未完成，请检查服务日志及本机配置")
	}
	return errors.New("导入或解析检查失败，已恢复原配置，请检查订阅和上游")
}

func (web *webAPI) applyBusinessDNS(ctx context.Context, c dnsforward.Config) error {
	config.RLock()
	dns, src, doh := config.DNS, config.Clients.Sources, config.HTTPConfig.DoH
	config.RUnlock()
	dns.Config = c
	conf, err := newServerConfig(&dns, src, web.tlsManager.extendedTLSConfig(), doh, web.tlsManager, web.httpReg, globalContext.clients.storage, web.tlsManager.confModifier)
	if err != nil {
		return err
	}
	return globalContext.dnsServer.Reconfigure(ctx, conf)
}
