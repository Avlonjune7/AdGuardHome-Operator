package filtering

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AdguardTeam/AdGuardHome/internal/aghhttp"
	"github.com/AdguardTeam/AdGuardHome/internal/aghrenameio"
)

// operatorOverrides maps exact client IPs to lines.  A present empty value
// forces the default rewrite line.
type operatorOverrides map[netip.Addr]Operator

func (db *operatorDB) overridesPath() string {
	return filepath.Join(filepath.Dir(db.path), "operator-overrides.json")
}

func (db *operatorDB) loadOverrides() (err error) {
	overrides := operatorOverrides{}
	data, err := os.ReadFile(db.overridesPath())
	if err == nil {
		err = json.Unmarshal(data, &overrides)
		if err != nil {
			return err
		}
		if overrides == nil {
			return fmt.Errorf("expected object")
		}
		for ip, operator := range overrides {
			if !ip.IsValid() || ip.Is4In6() || ip.Zone() != "" || !operator.valid() {
				return fmt.Errorf("invalid override for %q", ip)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	db.overrides.Store(&overrides)

	return nil
}

// updateOverride saves a new snapshot before publishing it.  A nil operator
// removes the rule and restores automatic selection.
func (db *operatorDB) updateOverride(ip netip.Addr, operator *Operator) (err error) {
	db.mu.Lock()
	defer db.mu.Unlock()

	next := maps.Clone(*db.overrides.Load())
	if operator == nil {
		delete(next, ip)
	} else {
		next[ip] = *operator
	}

	file, err := aghrenameio.NewPendingFile(db.overridesPath(), 0o600)
	if err != nil {
		return err
	}

	err = json.NewEncoder(file).Encode(next)
	err = aghrenameio.WithDeferredCleanup(err, file)
	if err != nil {
		return err
	}

	db.overrides.Store(&next)

	return nil
}

// resolveOperator is shared by DNS rewrites and the administrative lookup.
func (d *DNSFilter) resolveOperator(ip netip.Addr) (automatic, effective Operator, overridden bool) {
	automatic = d.ClientOperator(ip)
	if d.operators != nil {
		effective, overridden = (*d.operators.overrides.Load())[ip.Unmap().WithZone("")]
	}
	if !overridden {
		effective = automatic
	}

	return automatic, effective, overridden
}

func parseOverrideIP(s string) (ip netip.Addr, ok bool) {
	ip, err := netip.ParseAddr(strings.TrimSpace(s))

	return ip.Unmap(), err == nil && ip.Zone() == ""
}

func (d *DNSFilter) handleOperatorLookup(w http.ResponseWriter, r *http.Request) {
	ip, ok := parseOverrideIP(r.URL.Query().Get("ip"))
	if !ok {
		http.Error(w, "请输入单个有效的 IPv4 或 IPv6 地址", http.StatusBadRequest)

		return
	}

	automatic, effective, overridden := d.resolveOperator(ip)
	resp := struct {
		IP         netip.Addr `json:"ip"`
		Automatic  Operator   `json:"automatic"`
		Effective  Operator   `json:"effective"`
		Overridden bool       `json:"overridden"`
	}{ip, automatic, effective, overridden}
	aghhttp.WriteJSONResponseOK(r.Context(), d.logger, w, r, resp)
}

type operatorOverrideJSON struct {
	IP       netip.Addr `json:"ip"`
	Operator Operator   `json:"operator"`
}

func (d *DNSFilter) handleOperatorOverrides(w http.ResponseWriter, r *http.Request) {
	overrides := *d.operators.overrides.Load()
	resp := make([]operatorOverrideJSON, 0, len(overrides))
	for ip, operator := range overrides {
		resp = append(resp, operatorOverrideJSON{IP: ip, Operator: operator})
	}
	slices.SortFunc(resp, func(a, b operatorOverrideJSON) int { return a.IP.Compare(b.IP) })

	aghhttp.WriteJSONResponseOK(r.Context(), d.logger, w, r, resp)
}

func (d *DNSFilter) handleOperatorOverrideUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IP       string    `json:"ip"`
		Operator *Operator `json:"operator"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "无效的单 IP 规则", http.StatusBadRequest)

		return
	}
	ip, ok := parseOverrideIP(req.IP)
	if !ok {
		http.Error(w, "请输入单个有效的 IPv4 或 IPv6 地址", http.StatusBadRequest)

		return
	}
	if req.Operator == nil || !req.Operator.valid() {
		http.Error(w, "请选择有效线路", http.StatusBadRequest)

		return
	}

	d.writeOperatorOverride(w, r, ip, req.Operator)
}

func (d *DNSFilter) handleOperatorOverrideDelete(w http.ResponseWriter, r *http.Request) {
	ip, ok := parseOverrideIP(r.URL.Query().Get("ip"))
	if !ok {
		http.Error(w, "请输入单个有效的 IPv4 或 IPv6 地址", http.StatusBadRequest)

		return
	}

	d.writeOperatorOverride(w, r, ip, nil)
}

func (d *DNSFilter) writeOperatorOverride(w http.ResponseWriter, r *http.Request, ip netip.Addr, operator *Operator) {
	err := d.operators.updateOverride(ip, operator)
	if err != nil {
		d.logger.ErrorContext(r.Context(), "saving operator overrides", "error", err)
		http.Error(w, "保存单 IP 线路规则失败", http.StatusInternalServerError)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
