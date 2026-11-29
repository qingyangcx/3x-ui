package sub

import (
	"reflect"
	"slices"
	"testing"

	yaml "github.com/goccy/go-yaml"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

type clashTestGroup struct {
	Name      string   `yaml:"name"`
	Type      string   `yaml:"type"`
	Proxies   []string `yaml:"proxies"`
	URL       string   `yaml:"url"`
	Interval  int      `yaml:"interval"`
	Tolerance int      `yaml:"tolerance"`
}

type clashTestProfile struct {
	Proxies []struct {
		Name string `yaml:"name"`
	} `yaml:"proxies"`
	ProxyGroups []clashTestGroup `yaml:"proxy-groups"`
	Rules       []string         `yaml:"rules"`
}

func (p clashTestProfile) proxyNames() []string {
	names := make([]string, 0, len(p.Proxies))
	for _, proxy := range p.Proxies {
		names = append(names, proxy.Name)
	}
	return names
}

func parseClashTestProfile(t *testing.T, body []byte) clashTestProfile {
	t.Helper()
	var profile clashTestProfile
	if err := yaml.Unmarshal(body, &profile); err != nil {
		t.Fatalf("parse Clash YAML: %v", err)
	}
	return profile
}

func renderClashTestProfile(t *testing.T, config map[string]any) clashTestProfile {
	t.Helper()
	body, err := marshalClashYAML(config)
	if err != nil {
		t.Fatalf("marshalClashYAML: %v", err)
	}
	return parseClashTestProfile(t, body)
}

func autoGroupOf(members ...string) clashTestGroup {
	return clashTestGroup{
		Name: "AUTO", Type: "url-test", Proxies: members,
		URL: "http://www.gstatic.com/generate_204", Interval: 300, Tolerance: 50,
	}
}

func proxyGroupOf(members ...string) clashTestGroup {
	return clashTestGroup{Name: "PROXY", Type: "select", Proxies: members}
}

func clashTestNode(name string) map[string]any {
	return map[string]any{"name": name, "type": "vless", "server": "203.0.113.5", "port": 443}
}

// Catches an AUTO group that is missing, lists DIRECT or the info node, or lags behind the
// de-duplicated names (Mihomo refuses a node sharing a group's name); PROXY leads with AUTO.
func TestNewClashConfigAutoGroup(t *testing.T) {
	infoNode := func() map[string]any { return (statusNode{remark: "info"}).clashProxy() }
	tests := []struct {
		name    string
		proxies []map[string]any
		want    []clashTestGroup
	}{
		{
			name:    "multiple nodes",
			proxies: []map[string]any{clashTestNode("de"), clashTestNode("jp")},
			want:    []clashTestGroup{proxyGroupOf("AUTO", "de", "jp", "DIRECT"), autoGroupOf("de", "jp")},
		},
		{
			name:    "single node",
			proxies: []map[string]any{clashTestNode("sony-tv")},
			want:    []clashTestGroup{proxyGroupOf("AUTO", "sony-tv", "DIRECT"), autoGroupOf("sony-tv")},
		},
		{
			name:    "duplicate and empty names",
			proxies: []map[string]any{clashTestNode("de"), clashTestNode("de"), clashTestNode("")},
			want: []clashTestGroup{
				proxyGroupOf("AUTO", "de", "de-2", "vless-203.0.113.5-443", "DIRECT"),
				autoGroupOf("de", "de-2", "vless-203.0.113.5-443"),
			},
		},
		{
			name:    "nodes named like the generated groups",
			proxies: []map[string]any{clashTestNode("AUTO"), clashTestNode("PROXY")},
			want: []clashTestGroup{
				proxyGroupOf("AUTO", "AUTO-2", "PROXY-2", "DIRECT"),
				autoGroupOf("AUTO-2", "PROXY-2"),
			},
		},
		{
			name:    "info node ahead of real nodes",
			proxies: []map[string]any{infoNode(), clashTestNode("de")},
			want:    []clashTestGroup{proxyGroupOf("AUTO", "de", "DIRECT"), autoGroupOf("de")},
		},
		{
			name:    "info node alone",
			proxies: []map[string]any{infoNode()},
			want:    []clashTestGroup{proxyGroupOf("AUTO", "info", "DIRECT"), autoGroupOf("info")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile := renderClashTestProfile(t, newClashConfig(tt.proxies))
			if !reflect.DeepEqual(profile.ProxyGroups, tt.want) {
				t.Fatalf("proxy-groups =\n%+v\nwant\n%+v", profile.ProxyGroups, tt.want)
			}
			if !reflect.DeepEqual(profile.Rules, []string{"MATCH,PROXY"}) {
				t.Fatalf("rules = %v, want [MATCH,PROXY]", profile.Rules)
			}
		})
	}
}

// Catches AUTO listing names the client never receives: legacy filters out the VLESS
// node, and the two VMess nodes share a remark, so only the final names may appear.
func TestGetClashAutoGroupListsDeliveredNodes(t *testing.T) {
	const vmessTLS = `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"vm.example.com"}}`
	tests := []struct {
		name      string
		legacy    bool
		wantNames []string
	}{
		{name: "mihomo", legacy: false, wantNames: []string{"edge", "edge-2", "vl"}},
		{name: "legacy", legacy: true, wantNames: []string{"edge", "edge-2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seedSubDB(t)
			for i, port := range []int{4701, 4702} {
				ib := seedSubProtocolInbound(t, "s1", "vm"+string(rune('a'+i)), port, i+1, vmessTLS, model.VMESS)
				if err := database.GetDB().Model(ib).Update("remark", "edge").Error; err != nil {
					t.Fatalf("rename inbound: %v", err)
				}
			}
			seedSubInbound(t, "s1", "vl", 4703, 3, `{"network":"tcp","security":"none"}`)

			clash := NewSubClashService(false, "", false, NewSubService("{{INBOUND}}"))
			get := clash.GetClash
			if tt.legacy {
				get = clash.GetClashLegacy
			}
			body, _, err := get("s1", "req.example.com")
			if err != nil {
				t.Fatalf("get Clash: %v", err)
			}
			profile := parseClashTestProfile(t, []byte(body))
			if names := profile.proxyNames(); !slices.Equal(names, tt.wantNames) {
				t.Fatalf("proxy names = %v, want %v", names, tt.wantNames)
			}
			want := []clashTestGroup{
				proxyGroupOf(append(append([]string{"AUTO"}, tt.wantNames...), "DIRECT")...),
				autoGroupOf(tt.wantNames...),
			}
			if !reflect.DeepEqual(profile.ProxyGroups, want) {
				t.Fatalf("proxy-groups =\n%+v\nwant\n%+v", profile.ProxyGroups, want)
			}
		})
	}
}

// A local template's proxy-groups replace the generated list wholesale, so a template
// that names its own AUTO must keep exactly that one; plain rules may target AUTO.
func TestGetClashAutoGroupWithLocalCustomRouting(t *testing.T) {
	tests := []struct {
		name       string
		rules      string
		wantGroups []clashTestGroup
		wantRules  []string
	}{
		{
			name:       "rules targeting the generated AUTO",
			rules:      "- DOMAIN-SUFFIX,example.com,AUTO\n- MATCH,PROXY\n",
			wantGroups: []clashTestGroup{proxyGroupOf("AUTO", "node", "DIRECT"), autoGroupOf("node")},
			wantRules:  []string{"DOMAIN-SUFFIX,example.com,AUTO", "MATCH,PROXY"},
		},
		{
			name: "template defining its own AUTO",
			rules: `proxy-groups:
  - {name: AUTO, type: select, proxies: [DIRECT]}
  - {name: PROXY, type: select, proxies: [AUTO, DIRECT]}
rules:
  - MATCH,PROXY
`,
			wantGroups: []clashTestGroup{
				{Name: "AUTO", Type: "select", Proxies: []string{"DIRECT"}},
				proxyGroupOf("AUTO", "DIRECT"),
			},
			wantRules: []string{"MATCH,PROXY"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seedSubDB(t)
			seedSubInbound(t, "s1", "node", 4711, 1, `{"network":"tcp","security":"none"}`)
			body, _, err := NewSubClashService(true, tt.rules, false, NewSubService("{{INBOUND}}")).GetClash("s1", "req.example.com")
			if err != nil {
				t.Fatalf("GetClash: %v", err)
			}
			profile := parseClashTestProfile(t, []byte(body))
			if !reflect.DeepEqual(profile.ProxyGroups, tt.wantGroups) {
				t.Fatalf("proxy-groups =\n%+v\nwant\n%+v", profile.ProxyGroups, tt.wantGroups)
			}
			if !reflect.DeepEqual(profile.Rules, tt.wantRules) {
				t.Fatalf("rules = %v, want %v", profile.Rules, tt.wantRules)
			}
		})
	}
}

// Catches a remote merge that rejects AUTO references, duplicates AUTO, edits a remote
// PROXY, or keeps the panel's PROXY pointing at a remote AUTO that may loop back to it.
func TestMergeRemoteClashRulesAutoGroup(t *testing.T) {
	tests := []struct {
		name       string
		remote     string
		wantGroups []clashTestGroup
	}{
		{
			name: "remote group and rule targeting the generated AUTO",
			remote: `proxy-groups:
  - {name: Video, type: select, proxies: [AUTO, DIRECT]}
rules:
  - DOMAIN-SUFFIX,video.example,Video
  - DOMAIN-SUFFIX,example.com,AUTO
  - MATCH,PROXY
`,
			wantGroups: []clashTestGroup{
				{Name: "Video", Type: "select", Proxies: []string{"AUTO", "DIRECT"}},
				proxyGroupOf("AUTO", "vpn-node", "DIRECT"),
				autoGroupOf("vpn-node"),
			},
		},
		{
			name: "remote PROXY",
			remote: `proxy-groups:
  - {name: PROXY, type: select, proxies: [vpn-node, DIRECT]}
rules:
  - MATCH,PROXY
`,
			wantGroups: []clashTestGroup{proxyGroupOf("vpn-node", "DIRECT"), autoGroupOf("vpn-node")},
		},
		{
			name: "remote AUTO referencing PROXY",
			remote: `proxy-groups:
  - {name: AUTO, type: select, proxies: [PROXY, DIRECT]}
rules:
  - MATCH,AUTO
`,
			wantGroups: []clashTestGroup{
				{Name: "AUTO", Type: "select", Proxies: []string{"PROXY", "DIRECT"}},
				proxyGroupOf("vpn-node", "DIRECT"),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := newClashConfig([]map[string]any{{"name": "vpn-node", "type": "vless"}})
			if err := mergeRemoteClashRulesYAML(base, tt.remote, false); err != nil {
				t.Fatalf("merge: %v", err)
			}
			profile := renderClashTestProfile(t, base)
			if !reflect.DeepEqual(profile.ProxyGroups, tt.wantGroups) {
				t.Fatalf("proxy-groups =\n%+v\nwant\n%+v", profile.ProxyGroups, tt.wantGroups)
			}
		})
	}
}

// Fetch-time validation must check a remote document against the groups the profile
// really has, or a template targeting AUTO is refused before it ever renders.
func TestNormalizeClashRoutingAcceptsGeneratedAutoGroup(t *testing.T) {
	const remote = `proxy-groups:
  - {name: Video, type: select, proxies: [AUTO, PROXY]}
rules:
  - DOMAIN-SUFFIX,video.example,Video
  - MATCH,AUTO
`
	if _, _, err := normalizeClashRouting([]byte(remote)); err != nil {
		t.Fatalf("normalizeClashRouting: %v", err)
	}
}
