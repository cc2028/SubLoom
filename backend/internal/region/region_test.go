package region

import "testing"

func TestDetect(t *testing.T) {
	cases := []struct {
		name   string
		server string
		want   string
	}{
		{"🇭🇰 香港 01", "node1.example.com", "HK"},
		{"日本 东京 BGP", "1.2.3.4", "JP"},
		{"新加坡 狮城 IPLC", "1.2.3.4", "SG"},
		{"LAX-01 Premium", "1.2.3.4", "US"},
		{"HK01-VLESS", "1.2.3.4", "HK"},
		{"Node-01", "fra-01.example.net", "DE"},
		{"Node-02", "nrt.example.net", "JP"},
		{"Frankfurt Direct", "1.1.1.1", "DE"},
		{"Amsterdam V2", "1.1.1.1", "NL"},
		// Word boundary safety: "internal" contains "in", "train" contains "in", "desktop" contains "de"
		{"internal-proxy-01", "myproxy.example.com", "OTHER"},
		{"desktop-relay", "relay.example.com", "OTHER"},
		// Bare "港" false-positive safety & HK-specific phrases
		{"高雄港节点", "1.1.1.1", "TW"},
		{"空港东京", "1.1.1.1", "JP"},
		{"连云港中转", "1.1.1.1", "OTHER"},
		{"深港专线01", "1.1.1.1", "HK"},
		{"港01", "1.1.1.1", "HK"},
		// Ambiguous lowercase English words ("in", "my", "it", "id") vs uppercase ISO codes
		{"My Server 01", "1.1.1.1", "OTHER"},
		{"Server in Cloud", "1.1.1.1", "OTHER"},
		{"Node id 01", "1.1.1.1", "OTHER"},
		{"Try it fast", "1.1.1.1", "OTHER"},
		{"MY-01 Premium", "1.1.1.1", "MY"},
		{"IN-01 Mumbai", "1.1.1.1", "IN"},
		{"ID-02 Node", "1.1.1.1", "ID"},
		{"IT-01 Node", "1.1.1.1", "IT"},
	}

	for _, tc := range cases {
		got := Detect(tc.name, tc.server)
		if got != tc.want {
			t.Errorf("Detect(%q, %q) = %q, want %q", tc.name, tc.server, got, tc.want)
		}
	}
}

func TestNormalizeBracketRegionPrefix(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"[Hong Kong] 香港2 [超高速]", "🇭🇰香港2 [超高速]"},
		{"[TW] 台湾 [超高速]", "🇹🇼台湾 [超高速]"},
		{"[Korea] 韩国2 [超高速]", "🇰🇷韩国2 [超高速]"},
		{"[Japan] 日本2 [超高速]", "🇯🇵日本2 [超高速]"},
		{"[Singapore] 新加坡2 [超高速]", "🇸🇬新加坡2 [超高速]"},
		{"[US] 美国 01", "🇺🇸美国 01"},
		{"[Myanmar] 缅甸 01", "🇲🇲缅甸 01"},
		{"[Cambodia] 柬埔寨 01", "🇰🇭柬埔寨 01"},
		{"[Nepal] 尼泊尔 01", "🇳🇵尼泊尔 01"},
		{"[Bangladesh] 孟加拉 01", "🇧🇩孟加拉 01"},
		{"[Pakistan] 巴基斯坦 01", "🇵🇰巴基斯坦 01"},
		{"[Saudi Arabia] 沙特 01", "🇸🇦沙特 01"},
		{"[Israel] 以色列 01", "🇮🇱以色列 01"},
		{"[Iraq] 伊拉克 01", "🇮🇶伊拉克 01"},
		{"[Bahrain] 巴林 01", "🇧🇭巴林 01"},
		{"[Oman] 阿曼 01", "🇴🇲阿曼 01"},
		{"[Qatar] 卡塔尔 01", "🇶🇦卡塔尔 01"},
		{"[Norway] 挪威 01", "🇳🇴挪威 01"},
		{"[Romania] 罗马尼亚 01", "🇷🇴罗马尼亚 01"},
		{"[Finland] 芬兰 01", "🇫🇮芬兰 01"},
		{"[Egypt] 埃及 01", "🇪🇬埃及 01"},
		{"[Nigeria] 尼日利亚 01", "🇳🇬尼日利亚 01"},
		{"[Kenya] 肯尼亚 01", "🇰🇪肯尼亚 01"},
		{"[Ecuador] 厄瓜多尔 01", "🇪🇨厄瓜多尔 01"},
		{"[no] 不应误匹配", "[no] 不应误匹配"},
		{"[at] 不应误匹配", "[at] 不应误匹配"},
		{"[is] 不应误匹配", "[is] 不应误匹配"},
		{"[超高速] 节点", "[超高速] 节点"},
		{"🇭🇰 香港2 [超高速]", "🇭🇰 香港2 [超高速]"},
		{"普通节点", "普通节点"},
	}

	for _, tc := range cases {
		got := NormalizeBracketRegionPrefix(tc.name)
		if got != tc.want {
			t.Errorf("NormalizeBracketRegionPrefix(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}
