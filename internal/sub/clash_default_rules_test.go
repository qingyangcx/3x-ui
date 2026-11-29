package sub

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	yaml "github.com/goccy/go-yaml"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

var wantMihomoDefaultRules = []string{
	"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
	"IP-CIDR,100.64.0.0/10,DIRECT,no-resolve",
	"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
	"IP-CIDR,169.254.0.0/16,DIRECT,no-resolve",
	"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
	"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
	"IP-CIDR6,::1/128,DIRECT,no-resolve",
	"IP-CIDR6,fc00::/7,DIRECT,no-resolve",
	"IP-CIDR6,fe80::/10,DIRECT,no-resolve",
	"GEOSITE,category-ads-all,REJECT",
	"GEOSITE,private,DIRECT",
	"GEOSITE,cn,DIRECT",
	"GEOIP,CN,DIRECT",
	"MATCH,PROXY",
}

var wantLegacyDefaultRules = []string{
	"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
	"IP-CIDR,100.64.0.0/10,DIRECT,no-resolve",
	"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
	"IP-CIDR,169.254.0.0/16,DIRECT,no-resolve",
	"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
	"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
	"IP-CIDR6,::1/128,DIRECT,no-resolve",
	"IP-CIDR6,fc00::/7,DIRECT,no-resolve",
	"IP-CIDR6,fe80::/10,DIRECT,no-resolve",
	"GEOIP,CN,DIRECT",
	"MATCH,PROXY",
}

var wantMainlandGeoxURL = map[string]string{
	"geoip":   "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip.dat",
	"geosite": "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geosite.dat",
	"mmdb":    "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/country.mmdb",
}

type clashRulesProfile struct {
	ProxyGroups []struct {
		Name string `yaml:"name"`
	} `yaml:"proxy-groups"`
	Rules   []string          `yaml:"rules"`
	GeoxURL map[string]string `yaml:"geox-url"`
}

func parseClashRulesProfile(t *testing.T, body string) clashRulesProfile {
	t.Helper()
	var profile clashRulesProfile
	if err := yaml.Unmarshal([]byte(body), &profile); err != nil {
		t.Fatalf("parse Clash YAML: %v", err)
	}
	return profile
}

// assertClashRulesWellFormed catches a rule naming a group the profile lacks (Mihomo
// refuses the whole file), a duplicated rule, or a catch-all that is not last.
func assertClashRulesWellFormed(t *testing.T, profile clashRulesProfile) {
	t.Helper()
	targets := map[string]bool{"DIRECT": true, "REJECT": true}
	for _, group := range profile.ProxyGroups {
		targets[group.Name] = true
	}
	seen := make(map[string]bool, len(profile.Rules))
	for _, rule := range profile.Rules {
		if seen[rule] {
			t.Fatalf("rule %q is duplicated in %v", rule, profile.Rules)
		}
		seen[rule] = true
		parts := strings.Split(rule, ",")
		if parts[len(parts)-1] == "no-resolve" {
			parts = parts[:len(parts)-1]
		}
		if target := parts[len(parts)-1]; !targets[target] {
			t.Fatalf("rule %q targets %q, not a group of %v", rule, target, profile.ProxyGroups)
		}
	}
	if len(profile.Rules) == 0 || profile.Rules[len(profile.Rules)-1] != "MATCH,PROXY" {
		t.Fatalf("rules = %v, want MATCH,PROXY last", profile.Rules)
	}
}

// Catches a profile that still proxies China and LAN traffic, keeps GEOSITE or geox-url
// in a legacy Clash profile that cannot parse them, or loads geodata from blocked GitHub.
func TestGetClashDefaultRules(t *testing.T) {
	tests := []struct {
		name        string
		legacy      bool
		nodes       int
		wantRules   []string
		wantGeoxURL map[string]string
	}{
		{name: "mihomo multiple nodes", nodes: 2, wantRules: wantMihomoDefaultRules, wantGeoxURL: wantMainlandGeoxURL},
		{name: "mihomo single node", nodes: 1, wantRules: wantMihomoDefaultRules, wantGeoxURL: wantMainlandGeoxURL},
		{name: "legacy", legacy: true, nodes: 2, wantRules: wantLegacyDefaultRules},
	}
	const vmessTLS = `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"vm.example.com"}}`
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seedSubDB(t)
			for i := range tt.nodes {
				seedSubProtocolInbound(t, "s1", "vm"+string(rune('a'+i)), 4801+i, i+1, vmessTLS, model.VMESS)
			}
			clash := NewSubClashService(false, "", false, NewSubService("{{INBOUND}}"))
			get := clash.GetClash
			if tt.legacy {
				get = clash.GetClashLegacy
			}
			body, _, err := get("s1", "req.example.com")
			if err != nil {
				t.Fatalf("get Clash: %v", err)
			}
			profile := parseClashRulesProfile(t, body)
			if !slices.Equal(profile.Rules, tt.wantRules) {
				t.Fatalf("rules =\n%v\nwant\n%v", profile.Rules, tt.wantRules)
			}
			if !reflect.DeepEqual(profile.GeoxURL, tt.wantGeoxURL) {
				t.Fatalf("geox-url = %v, want %v", profile.GeoxURL, tt.wantGeoxURL)
			}
			assertClashRulesWellFormed(t, profile)
		})
	}
}

// Catches default rules mixed into, or replacing, an admin's own routing; a template that
// only reshapes groups keeps the defaults unless it drops a group they target.
func TestGetClashLocalCustomRoutingOverridesDefaultRules(t *testing.T) {
	tests := []struct {
		name      string
		rules     string
		wantRules []string
	}{
		{
			name:      "rule list with its own catch-all",
			rules:     "- DOMAIN-SUFFIX,example.com,DIRECT\n- MATCH,PROXY\n",
			wantRules: []string{"DOMAIN-SUFFIX,example.com,DIRECT", "MATCH,PROXY"},
		},
		{
			name:      "plain rule lines without a catch-all",
			rules:     "DOMAIN-SUFFIX,example.com,DIRECT\n",
			wantRules: []string{"DOMAIN-SUFFIX,example.com,DIRECT", "MATCH,PROXY"},
		},
		{
			name:      "template rules that are only the catch-all",
			rules:     "rules:\n  - MATCH,PROXY\n",
			wantRules: []string{"MATCH,PROXY"},
		},
		{
			name:      "template with groups but no rules",
			rules:     "proxy-groups:\n  - {name: PROXY, type: select, proxies: [node, DIRECT]}\n",
			wantRules: wantMihomoDefaultRules,
		},
		{
			name:      "template groups that drop PROXY",
			rules:     "proxy-groups:\n  - {name: Out, type: select, proxies: [node, DIRECT]}\n",
			wantRules: []string{"MATCH,PROXY"},
		},
		{name: "routing enabled with nothing configured", rules: "", wantRules: wantMihomoDefaultRules},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seedSubDB(t)
			seedSubInbound(t, "s1", "node", 4811, 1, `{"network":"tcp","security":"none"}`)
			body, _, err := NewSubClashService(true, tt.rules, false, NewSubService("{{INBOUND}}")).GetClash("s1", "req.example.com")
			if err != nil {
				t.Fatalf("GetClash: %v", err)
			}
			if rules := parseClashRulesProfile(t, body).Rules; !slices.Equal(rules, tt.wantRules) {
				t.Fatalf("rules =\n%v\nwant\n%v", rules, tt.wantRules)
			}
		})
	}
}

// Catches default rules prepended to, or swapped in for, a remote routing document,
// including one whose rules are exactly the panel's old catch-all.
func TestGetClashRemoteRoutingOverridesDefaultRules(t *testing.T) {
	tests := []struct {
		name      string
		remote    string
		wantRules []string
	}{
		{
			name:      "remote rules without a catch-all",
			remote:    "rules:\n  - DOMAIN-SUFFIX,remote.example,DIRECT\n",
			wantRules: []string{"DOMAIN-SUFFIX,remote.example,DIRECT", "MATCH,PROXY"},
		},
		{
			name:      "remote rules that are only the catch-all",
			remote:    "rules:\n  - MATCH,PROXY\n",
			wantRules: []string{"MATCH,PROXY"},
		},
	}
	const source = "https://example.com/routing.yaml"
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seedSubDB(t)
			seedSubInbound(t, "s1", "node", 4821, 1, `{"network":"tcp","security":"none"}`)
			oldResolver := routingSourceResolver
			t.Cleanup(func() { routingSourceResolver = oldResolver })
			routingSourceResolver = newRemoteRoutingResolver(remoteRoutingTestClient(func(*http.Request) (*http.Response, error) {
				return remoteRoutingResponse(http.StatusOK, tt.remote), nil
			}), false)
			primeRemoteRouting(t, routingSourceResolver, remoteRoutingClash, source)

			body, _, err := NewSubClashService(true, source, false, NewSubService("{{INBOUND}}")).GetClash("s1", "req.example.com")
			if err != nil {
				t.Fatalf("GetClash: %v", err)
			}
			if rules := parseClashRulesProfile(t, body).Rules; !slices.Equal(rules, tt.wantRules) {
				t.Fatalf("rules =\n%v\nwant\n%v", rules, tt.wantRules)
			}
		})
	}
}
