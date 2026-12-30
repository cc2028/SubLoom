package parser

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestParseURIsAllProtocols(t *testing.T) {
	vmessJSON := `{"v":"2","ps":"🇯🇵 Tokyo VMess","add":"jp.example.com","port":"443","id":"11111111-1111-1111-1111-111111111111","aid":"0","scy":"auto","net":"ws","type":"none","host":"cdn.jp.example.com","path":"/ws","tls":"tls","sni":"cdn.jp.example.com"}`
	vmessURI := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON))

	ssCred := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:my-secret-pass"))
	ssURI := "ss://" + ssCred + "@sg.example.com:8388#%F0%9F%87%B8%F0%9F%87%AC%20Singapore%20SS"

	ssLegacy := "ss://" + base64.StdEncoding.EncodeToString([]byte("chacha20-ietf-poly1305:pass123@us.example.com:9000")) + "#US-Legacy"

	lines := strings.Join([]string{
		"vless://22222222-2222-2222-2222-222222222222@hk.example.com:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=PUBKEY123&sid=abcd&type=tcp#%F0%9F%87%AD%F0%9F%87%B0%20HK%20Reality",
		vmessURI,
		"trojan://trpass@tw.example.com:443?sni=tw.example.com&type=grpc&serviceName=grpcSvc#TW-Trojan",
		ssURI,
		ssLegacy,
		"hy2://hy2pass@de.example.com:8443?sni=de.example.com&obfs=salamander&obfs-password=obfspass&insecure=1#DE-HY2",
		"tuic://33333333-3333-3333-3333-333333333333:tuicpass@kr.example.com:443?sni=kr.example.com&congestion_control=bbr&udp_relay_mode=native#KR-TUIC",
		"socks5://user1:pass1@10.0.0.1:1080#Home-Socks",
		"https://u2:p2@proxy.example.com:8080#HTTPS-Proxy",
		"invalid-line-should-warn",
	}, "\n")

	// Test raw lines
	nodes, warns, err := ParseAny(lines)
	if err != nil {
		t.Fatalf("ParseAny lines error: %v", err)
	}
	if len(nodes) != 9 {
		t.Fatalf("expected 9 parsed nodes, got %d", len(nodes))
	}
	if len(warns) != 1 {
		t.Fatalf("expected 1 warning for invalid line, got %d", len(warns))
	}

	// Verify VLESS Reality fields
	if nodes[0].Protocol != "vless" || nodes[0].AutoRegion != "HK" || nodes[0].Config.RealityPublicKey != "PUBKEY123" || nodes[0].Config.Flow != "xtls-rprx-vision" {
		t.Errorf("unexpected VLESS parse: %+v", nodes[0])
	}
	// Verify VMess WS TLS
	if nodes[1].Protocol != "vmess" || nodes[1].AutoRegion != "JP" || nodes[1].Config.Network != "ws" || !nodes[1].Config.TLS {
		t.Errorf("unexpected VMess parse: %+v", nodes[1])
	}
	// Verify Trojan gRPC
	if nodes[2].Protocol != "trojan" || nodes[2].AutoRegion != "TW" || nodes[2].Config.ServiceName != "grpcSvc" {
		t.Errorf("unexpected Trojan parse: %+v", nodes[2])
	}
	// Verify SS SIP002 & Legacy
	if nodes[3].Protocol != "ss" || nodes[3].Config.Method != "aes-256-gcm" || nodes[3].AutoRegion != "SG" {
		t.Errorf("unexpected SS SIP002 parse: %+v", nodes[3])
	}
	if nodes[4].Protocol != "ss" || nodes[4].Config.Method != "chacha20-ietf-poly1305" || nodes[4].AutoRegion != "US" {
		t.Errorf("unexpected SS legacy parse: %+v", nodes[4])
	}
	// Verify Hysteria2
	if nodes[5].Protocol != "hysteria2" || nodes[5].Config.Obfs != "salamander" || !nodes[5].Config.SkipCertVerify || nodes[5].AutoRegion != "DE" {
		t.Errorf("unexpected HY2 parse: %+v", nodes[5])
	}
	// Verify TUIC
	if nodes[6].Protocol != "tuic" || nodes[6].Config.CongestionControl != "bbr" || nodes[6].AutoRegion != "KR" {
		t.Errorf("unexpected TUIC parse: %+v", nodes[6])
	}
	// Verify SOCKS5 & HTTP
	if nodes[7].Protocol != "socks5" || nodes[7].Config.Username != "user1" {
		t.Errorf("unexpected SOCKS5 parse: %+v", nodes[7])
	}
	if nodes[8].Protocol != "http" || !nodes[8].Config.TLS {
		t.Errorf("unexpected HTTPS parse: %+v", nodes[8])
	}

	// Test Base64 encoded subscription blob
	b64 := base64.StdEncoding.EncodeToString([]byte(lines))
	b64Nodes, _, err := ParseAny(b64)
	if err != nil || len(b64Nodes) != 9 {
		t.Fatalf("Base64 ParseAny failed: len=%d err=%v", len(b64Nodes), err)
	}
}

func TestParseClashYAMLAndSingboxJSON(t *testing.T) {
	clashYAML := `
proxies:
  - name: "🇭🇰 香港 01"
    type: vless
    server: hk1.example.com
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
    tls: true
    servername: hk1.example.com
    network: ws
    ws-opts:
      path: /vless
      headers:
        Host: hk1.example.com
  - name: "🇯🇵 日本 HY2"
    type: hysteria2
    server: jp1.example.com
    port: 8443
    password: secret
    sni: jp1.example.com
`
	nodes, _, err := ParseAny(clashYAML)
	if err != nil || len(nodes) != 2 {
		t.Fatalf("ParseAny Clash YAML failed: len=%d err=%v", len(nodes), err)
	}
	if nodes[0].Config.Path != "/vless" || nodes[0].Config.Host != "hk1.example.com" {
		t.Errorf("unexpected clash ws-opts: %+v", nodes[0].Config)
	}

	singboxJSON := `{
		"outbounds": [
			{"type": "direct", "tag": "direct"},
			{
				"type": "shadowsocks",
				"tag": "🇸🇬 SG-SS",
				"server": "sg.example.com",
				"server_port": 8388,
				"method": "2022-blake3-aes-128-gcm",
				"password": "key"
			}
		]
	}`
	sbNodes, _, err := ParseAny(singboxJSON)
	if err != nil || len(sbNodes) != 1 || sbNodes[0].Protocol != "ss" || sbNodes[0].AutoRegion != "SG" {
		t.Fatalf("ParseAny Sing-box JSON failed: nodes=%+v err=%v", sbNodes, err)
	}
}

func TestParseUserinfo(t *testing.T) {
	u := ParseUserinfo("upload=1024; download=2048; total=1048576; expire=1799999999")
	if u == nil || u.Upload != 1024 || u.Download != 2048 || u.Total != 1048576 || u.Expire != 1799999999 {
		t.Fatalf("unexpected userinfo: %+v", u)
	}
}

func TestParserEdgeCasesAndFingerprints(t *testing.T) {
	// 1. Two VLESS+WS nodes on same CDN host/port/UUID with different paths must have distinct fingerprints & endpoint keys
	n1, err := ParseURI("vless://11111111-1111-1111-1111-111111111111@cdn.example.com:443?type=ws&path=/hk&host=hk.cdn.com&security=tls&sni=cdn.example.com#HK")
	if err != nil {
		t.Fatalf("parse n1: %v", err)
	}
	n2, err := ParseURI("vless://11111111-1111-1111-1111-111111111111@cdn.example.com:443?type=ws&path=/jp&host=jp.cdn.com&security=tls&sni=cdn.example.com#JP")
	if err != nil {
		t.Fatalf("parse n2: %v", err)
	}
	subID := uint(1)
	if ComputeFingerprint(&subID, n1.Protocol, n1.Server, n1.Port, n1.Config) == ComputeFingerprint(&subID, n2.Protocol, n2.Server, n2.Port, n2.Config) {
		t.Fatal("expected distinct fingerprints for CDN nodes with different WS paths")
	}
	if ComputeEndpointKey(n1.Protocol, n1.Server, n1.Port, n1.Config) == ComputeEndpointKey(n2.Protocol, n2.Server, n2.Port, n2.Config) {
		t.Fatal("expected distinct endpoint keys for CDN nodes with different WS paths")
	}

	// 2. Uppercase schemes VMESS:// and SS:// must parse cleanly
	vmessJSON := `{"v":"2","ps":"HK-Upper","add":"hk.example.com","port":"443","id":"11111111-1111-1111-1111-111111111111","aid":"0"}`
	if _, err := ParseURI("VMESS://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON))); err != nil {
		t.Fatalf("uppercase VMESS:// failed: %v", err)
	}
	ssCred := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:pass"))
	if _, err := ParseURI("SS://" + ssCred + "@hk.example.com:8388#HK-SS"); err != nil {
		t.Fatalf("uppercase SS:// failed: %v", err)
	}

	// 3. Empty hostname must be rejected
	for _, bad := range []string{
		"vless://11111111-1111-1111-1111-111111111111@:443#bad",
		"trojan://pass@:443#bad",
		"hy2://pass@:443#bad",
		"tuic://11111111-1111-1111-1111-111111111111:pass@:443#bad",
		"socks5://:1080#bad",
		"http://:80#bad",
	} {
		if _, err := ParseURI(bad); err == nil {
			t.Errorf("expected error for empty hostname URI %q", bad)
		}
	}

	// 4. Sing-box JSON array + plugin_opts + server_ports + Clash v2ray-http-upgrade
	sbArray := `[
		{"type":"shadowsocks","tag":"SG-Obfs","server":"sg.example.com","server_port":8388,"method":"aes-128-gcm","password":"p","plugin":"obfs-local","plugin_opts":"obfs=http;obfs-host=bing.com"},
		{"type":"hysteria2","tag":"JP-Hop","server":"jp.example.com","server_port":443,"server_ports":["20000:30000"],"password":"hp"}
	]`
	sbNodes, _, err := ParseAny(sbArray)
	if err != nil || len(sbNodes) != 2 {
		t.Fatalf("Sing-box array parse failed: len=%d err=%v", len(sbNodes), err)
	}
	if sbNodes[0].Config.PluginOpts["obfs"] != "http" || sbNodes[1].Config.Ports != "20000-30000" {
		t.Errorf("unexpected singbox parsed opts: %+v / %+v", sbNodes[0].Config, sbNodes[1].Config)
	}

	clashUpgrade := `
proxies:
  - name: "US-Upgrade"
    type: vless
    server: us.example.com
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
    tls: true
    network: ws
    ws-opts:
      v2ray-http-upgrade: true
      path: /up
`
	cNodes, _, err := ParseAny(clashUpgrade)
	if err != nil || len(cNodes) != 1 || cNodes[0].Config.Network != "httpupgrade" {
		t.Fatalf("expected httpupgrade network from clash v2ray-http-upgrade, got %+v err=%v", cNodes, err)
	}
}

func TestExtractAndFilterInfoNodes(t *testing.T) {
	input := []ParsedNode{
		{Name: "套餐到期：2026-12-17", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "剩余流量：21.25 GB", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "客服邮箱：support@example.com", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "距离下次重置剩余：8 天", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "官网：example.com", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "备用官网：backup.example.com", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "永久导航 xx.one", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "📢 永久导航：https://xx.one", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "免翻墙网址 xx.com", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "节点超时需要打开DNS覆写", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "⚠️ 节点超时需要打开 dns 覆写", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "免费套餐均不保证速率和连接", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "防失联：xx.org", Protocol: "ss", Server: "info.example.com", Port: 443},
		{Name: "香港 01", Protocol: "vless", Server: "hk1.example.com", Port: 443, AutoRegion: "HK"},
		{Name: "日本 02 DNS优化", Protocol: "vless", Server: "jp2.example.com", Port: 443, AutoRegion: "JP"},
	}

	filtered, info := ExtractAndFilterInfoNodes(input)
	if len(filtered) != 2 || filtered[0].Name != "香港 01" || filtered[1].Name != "日本 02 DNS优化" {
		t.Fatalf("expected only real nodes '香港 01' and '日本 02 DNS优化', got %+v", filtered)
	}
	if info == nil {
		t.Fatal("expected parsed SubscriptionUserinfo, got nil")
	}
	wantBytes := int64(21.25 * 1024 * 1024 * 1024)
	if info.Remaining != wantBytes {
		t.Errorf("expected remaining=%d, got %d", wantBytes, info.Remaining)
	}
	if info.Expire == 0 {
		t.Errorf("expected non-zero expire timestamp")
	}
}

func TestParseSingleClashYAMLFragments(t *testing.T) {
	// 1. Indented inline flow-style YAML list item
	flowYAML := "  - { name: 'g01-vl', type: 'vless', server: 'g01.example.top', port: '443', uuid: '844bb0c8-1111-2222-3333-444444444444', cipher: 'none', tls: true, udp: true, network: 'ws', ws-opts: {path: '/wl', headers: { Host: 'g01.example.top'}}}"
	nodes1, _, err := ParseAny(flowYAML)
	if err != nil || len(nodes1) != 1 {
		t.Fatalf("expected 1 node from flow YAML, got len=%d err=%v", len(nodes1), err)
	}
	n1 := nodes1[0]
	if n1.Name != "g01-vl" || n1.Protocol != "vless" || n1.Server != "g01.example.top" || n1.Port != 443 || n1.Config.Network != "ws" || n1.Config.Path != "/wl" || n1.Config.Host != "g01.example.top" || !n1.Config.TLS {
		t.Fatalf("unexpected parsed flow vless node: %+v", n1)
	}

	// 2. Indented multi-line YAML list item
	blockYAML := `  - name: g01-h2
    obfs: salamander
    obfs-password: vmi2222
    password: 86n1111
    port: 8443
    server: svr-g01.example.top
    sni: www.example.top
    type: hysteria2
    udp: true`
	nodes2, _, err := ParseAny(blockYAML)
	if err != nil || len(nodes2) != 1 {
		t.Fatalf("expected 1 node from indented block YAML, got len=%d err=%v", len(nodes2), err)
	}
	n2 := nodes2[0]
	if n2.Name != "g01-h2" || n2.Protocol != "hysteria2" || n2.Server != "svr-g01.example.top" || n2.Port != 8443 || n2.Config.Obfs != "salamander" || n2.Config.ObfsPassword != "vmi2222" || n2.Config.Password != "86n1111" || n2.Config.SNI != "www.example.top" {
		t.Fatalf("unexpected parsed block hysteria2 node: %+v", n2)
	}

	// 3. Bare single YAML map without leading '-' or 'proxies:'
	bareMap := `name: g01-bare
type: hysteria2
server: bare.example.top
port: 8443
password: secret`
	nodes3, _, err := ParseAny(bareMap)
	if err != nil || len(nodes3) != 1 || nodes3[0].Name != "g01-bare" {
		t.Fatalf("expected 1 node from bare map YAML, got %+v err=%v", nodes3, err)
	}
}
