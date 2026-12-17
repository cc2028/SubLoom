package region

import (
	"regexp"
	"strings"
)

// Info describes a recognized country/region.
type Info struct {
	Code   string `json:"code"`
	Flag   string `json:"flag"`
	NameZH string `json:"name_zh"`
	NameEN string `json:"name_en"`
}

type rule struct {
	info         Info
	substrings   []string
	wordPatterns []*regexp.Regexp
}

var catalog = []Info{
	{Code: "US", Flag: "🇺🇸", NameZH: "美国", NameEN: "United States"},
	{Code: "SG", Flag: "🇸🇬", NameZH: "新加坡", NameEN: "Singapore"},
	{Code: "JP", Flag: "🇯🇵", NameZH: "日本", NameEN: "Japan"},
	{Code: "CN", Flag: "🇨🇳", NameZH: "中国", NameEN: "China"},
	{Code: "HK", Flag: "🇭🇰", NameZH: "香港", NameEN: "Hong Kong"},
	{Code: "TW", Flag: "🇹🇼", NameZH: "台湾", NameEN: "Taiwan"},
	{Code: "KR", Flag: "🇰🇷", NameZH: "韩国", NameEN: "South Korea"},
	{Code: "GB", Flag: "🇬🇧", NameZH: "英国", NameEN: "United Kingdom"},
	{Code: "DE", Flag: "🇩🇪", NameZH: "德国", NameEN: "Germany"},
	{Code: "FR", Flag: "🇫🇷", NameZH: "法国", NameEN: "France"},
	{Code: "NL", Flag: "🇳🇱", NameZH: "荷兰", NameEN: "Netherlands"},
	{Code: "CA", Flag: "🇨🇦", NameZH: "加拿大", NameEN: "Canada"},
	{Code: "AU", Flag: "🇦🇺", NameZH: "澳大利亚", NameEN: "Australia"},
	{Code: "IN", Flag: "🇮🇳", NameZH: "印度", NameEN: "India"},
	{Code: "RU", Flag: "🇷🇺", NameZH: "俄罗斯", NameEN: "Russia"},
	{Code: "TR", Flag: "🇹🇷", NameZH: "土耳其", NameEN: "Turkey"},
	{Code: "BR", Flag: "🇧🇷", NameZH: "巴西", NameEN: "Brazil"},
	{Code: "AR", Flag: "🇦🇷", NameZH: "阿根廷", NameEN: "Argentina"},
	{Code: "MY", Flag: "🇲🇾", NameZH: "马来西亚", NameEN: "Malaysia"},
	{Code: "TH", Flag: "🇹🇭", NameZH: "泰国", NameEN: "Thailand"},
	{Code: "VN", Flag: "🇻🇳", NameZH: "越南", NameEN: "Vietnam"},
	{Code: "PH", Flag: "🇵🇭", NameZH: "菲律宾", NameEN: "Philippines"},
	{Code: "ID", Flag: "🇮🇩", NameZH: "印度尼西亚", NameEN: "Indonesia"},
	{Code: "CH", Flag: "🇨🇭", NameZH: "瑞士", NameEN: "Switzerland"},
	{Code: "SE", Flag: "🇸🇪", NameZH: "瑞典", NameEN: "Sweden"},
	{Code: "IT", Flag: "🇮🇹", NameZH: "意大利", NameEN: "Italy"},
	{Code: "ES", Flag: "🇪🇸", NameZH: "西班牙", NameEN: "Spain"},
	{Code: "PL", Flag: "🇵🇱", NameZH: "波兰", NameEN: "Poland"},
	{Code: "IE", Flag: "🇮🇪", NameZH: "爱尔兰", NameEN: "Ireland"},
	{Code: "AE", Flag: "🇦🇪", NameZH: "阿联酋", NameEN: "UAE"},
	{Code: "ZA", Flag: "🇿🇦", NameZH: "南非", NameEN: "South Africa"},
	// Asia & Middle East
	{Code: "MM", Flag: "🇲🇲", NameZH: "缅甸", NameEN: "Myanmar"},
	{Code: "KH", Flag: "🇰🇭", NameZH: "柬埔寨", NameEN: "Cambodia"},
	{Code: "NP", Flag: "🇳🇵", NameZH: "尼泊尔", NameEN: "Nepal"},
	{Code: "BD", Flag: "🇧🇩", NameZH: "孟加拉国", NameEN: "Bangladesh"},
	{Code: "PK", Flag: "🇵🇰", NameZH: "巴基斯坦", NameEN: "Pakistan"},
	{Code: "SA", Flag: "🇸🇦", NameZH: "沙特阿拉伯", NameEN: "Saudi Arabia"},
	{Code: "IL", Flag: "🇮🇱", NameZH: "以色列", NameEN: "Israel"},
	{Code: "IQ", Flag: "🇮🇶", NameZH: "伊拉克", NameEN: "Iraq"},
	{Code: "BH", Flag: "🇧🇭", NameZH: "巴林", NameEN: "Bahrain"},
	{Code: "OM", Flag: "🇴🇲", NameZH: "阿曼", NameEN: "Oman"},
	{Code: "QA", Flag: "🇶🇦", NameZH: "卡塔尔", NameEN: "Qatar"},
	{Code: "LA", Flag: "🇱🇦", NameZH: "老挝", NameEN: "Laos"},
	{Code: "MN", Flag: "🇲🇳", NameZH: "蒙古", NameEN: "Mongolia"},
	{Code: "KZ", Flag: "🇰🇿", NameZH: "哈萨克斯坦", NameEN: "Kazakhstan"},
	{Code: "UZ", Flag: "🇺🇿", NameZH: "乌兹别克斯坦", NameEN: "Uzbekistan"},
	{Code: "KW", Flag: "🇰🇼", NameZH: "科威特", NameEN: "Kuwait"},
	{Code: "JO", Flag: "🇯🇴", NameZH: "约旦", NameEN: "Jordan"},
	{Code: "LK", Flag: "🇱🇰", NameZH: "斯里兰卡", NameEN: "Sri Lanka"},
	{Code: "AM", Flag: "🇦🇲", NameZH: "亚美尼亚", NameEN: "Armenia"},
	{Code: "GE", Flag: "🇬🇪", NameZH: "格鲁吉亚", NameEN: "Georgia"},
	{Code: "AZ", Flag: "🇦🇿", NameZH: "阿塞拜疆", NameEN: "Azerbaijan"},
	// Europe
	{Code: "NO", Flag: "🇳🇴", NameZH: "挪威", NameEN: "Norway"},
	{Code: "FI", Flag: "🇫🇮", NameZH: "芬兰", NameEN: "Finland"},
	{Code: "DK", Flag: "🇩🇰", NameZH: "丹麦", NameEN: "Denmark"},
	{Code: "AT", Flag: "🇦🇹", NameZH: "奥地利", NameEN: "Austria"},
	{Code: "BE", Flag: "🇧🇪", NameZH: "比利时", NameEN: "Belgium"},
	{Code: "PT", Flag: "🇵🇹", NameZH: "葡萄牙", NameEN: "Portugal"},
	{Code: "GR", Flag: "🇬🇷", NameZH: "希腊", NameEN: "Greece"},
	{Code: "CZ", Flag: "🇨🇿", NameZH: "捷克", NameEN: "Czech Republic"},
	{Code: "HU", Flag: "🇭🇺", NameZH: "匈牙利", NameEN: "Hungary"},
	{Code: "RO", Flag: "🇷🇴", NameZH: "罗马尼亚", NameEN: "Romania"},
	{Code: "UA", Flag: "🇺🇦", NameZH: "乌克兰", NameEN: "Ukraine"},
	{Code: "IS", Flag: "🇮🇸", NameZH: "冰岛", NameEN: "Iceland"},
	{Code: "LU", Flag: "🇱🇺", NameZH: "卢森堡", NameEN: "Luxembourg"},
	{Code: "BG", Flag: "🇧🇬", NameZH: "保加利亚", NameEN: "Bulgaria"},
	{Code: "RS", Flag: "🇷🇸", NameZH: "塞尔维亚", NameEN: "Serbia"},
	{Code: "HR", Flag: "🇭🇷", NameZH: "克罗地亚", NameEN: "Croatia"},
	{Code: "SK", Flag: "🇸🇰", NameZH: "斯洛伐克", NameEN: "Slovakia"},
	{Code: "SI", Flag: "🇸🇮", NameZH: "斯洛文尼亚", NameEN: "Slovenia"},
	{Code: "LT", Flag: "🇱🇹", NameZH: "立陶宛", NameEN: "Lithuania"},
	{Code: "LV", Flag: "🇱🇻", NameZH: "拉脱维亚", NameEN: "Latvia"},
	{Code: "EE", Flag: "🇪🇪", NameZH: "爱沙尼亚", NameEN: "Estonia"},
	{Code: "MD", Flag: "🇲🇩", NameZH: "摩尔多瓦", NameEN: "Moldova"},
	{Code: "BY", Flag: "🇧🇾", NameZH: "白俄罗斯", NameEN: "Belarus"},
	{Code: "AL", Flag: "🇦🇱", NameZH: "阿尔巴尼亚", NameEN: "Albania"},
	{Code: "CY", Flag: "🇨🇾", NameZH: "塞浦路斯", NameEN: "Cyprus"},
	{Code: "MT", Flag: "🇲🇹", NameZH: "马耳他", NameEN: "Malta"},
	// Africa
	{Code: "EG", Flag: "🇪🇬", NameZH: "埃及", NameEN: "Egypt"},
	{Code: "NG", Flag: "🇳🇬", NameZH: "尼日利亚", NameEN: "Nigeria"},
	{Code: "KE", Flag: "🇰🇪", NameZH: "肯尼亚", NameEN: "Kenya"},
	{Code: "MA", Flag: "🇲🇦", NameZH: "摩洛哥", NameEN: "Morocco"},
	{Code: "DZ", Flag: "🇩🇿", NameZH: "阿尔及利亚", NameEN: "Algeria"},
	{Code: "TN", Flag: "🇹🇳", NameZH: "突尼斯", NameEN: "Tunisia"},
	{Code: "GH", Flag: "🇬🇭", NameZH: "加纳", NameEN: "Ghana"},
	{Code: "ET", Flag: "🇪🇹", NameZH: "埃塞俄比亚", NameEN: "Ethiopia"},
	{Code: "TZ", Flag: "🇹🇿", NameZH: "坦桑尼亚", NameEN: "Tanzania"},
	{Code: "MU", Flag: "🇲🇺", NameZH: "毛里求斯", NameEN: "Mauritius"},
	{Code: "AO", Flag: "🇦🇴", NameZH: "安哥拉", NameEN: "Angola"},
	// Americas & Oceania
	{Code: "MX", Flag: "🇲🇽", NameZH: "墨西哥", NameEN: "Mexico"},
	{Code: "CL", Flag: "🇨🇱", NameZH: "智利", NameEN: "Chile"},
	{Code: "CO", Flag: "🇨🇴", NameZH: "哥伦比亚", NameEN: "Colombia"},
	{Code: "PE", Flag: "🇵🇪", NameZH: "秘鲁", NameEN: "Peru"},
	{Code: "EC", Flag: "🇪🇨", NameZH: "厄瓜多尔", NameEN: "Ecuador"},
	{Code: "NZ", Flag: "🇳🇿", NameZH: "新西兰", NameEN: "New Zealand"},
	{Code: "OTHER", Flag: "🌐", NameZH: "其他", NameEN: "Other"},
}

var infoByCode map[string]Info
var rules []rule

func init() {
	infoByCode = make(map[string]Info, len(catalog))
	for _, c := range catalog {
		infoByCode[c.Code] = c
	}

	rawRules := []struct {
		code          string
		subs          []string
		words         []string
		upperWords    []string // 2-letter codes that collide with common lowercase English words (in/it/id/my)
		extraPatterns []string
	}{
		{"CN", []string{"🇨🇳", "中国", "回国", "上海", "北京", "深圳", "广州", "china"}, []string{"cn", "chn"}, nil, nil},
		{"HK", []string{"🇭🇰", "香港", "深港", "沪港", "广港", "京港", "港线", "港岛", "hong kong", "hongkong"}, []string{"hk", "hkg"}, nil, []string{`港\s*\d+`}},
		{"TW", []string{"🇹🇼", "台湾", "台灣", "台北", "高雄", "台中", "taiwan", "taipei"}, []string{"tw", "tpe"}, nil, nil},
		{"US", []string{"🇺🇸", "美国", "美國", "美西", "美东", "洛杉矶", "洛杉磯", "硅谷", "圣何塞", "西雅图", "纽约", "芝加哥", "达拉斯", "凤凰城", "华盛顿", "迈阿密", "united states", "america", "los angeles", "san jose", "silicon valley", "seattle", "new york", "dallas", "chicago", "phoenix", "miami", "ashburn", "oregon"}, []string{"us", "usa", "lax", "sjc", "sea", "nyc", "ewr", "ord", "dfw", "iad", "mia", "sfo"}, nil, nil},
		{"JP", []string{"🇯🇵", "日本", "东京", "東京", "大阪", "名古屋", "福冈", "北海道", "japan", "tokyo", "osaka"}, []string{"jp", "jpn", "nrt", "hnd", "kix", "tyo", "osa"}, nil, nil},
		{"SG", []string{"🇸🇬", "新加坡", "狮城", "獅城", "singapore"}, []string{"sg", "sgp", "sin"}, nil, nil},
		{"KR", []string{"🇰🇷", "韩国", "韓國", "首尔", "首爾", "春川", "korea", "seoul"}, []string{"kr", "kor", "icn", "sel"}, nil, nil},
		{"GB", []string{"🇬🇧", "英国", "英國", "伦敦", "倫敦", "united kingdom", "britain", "london"}, []string{"uk", "gb", "gbr", "lhr"}, nil, nil},
		{"DE", []string{"🇩🇪", "德国", "德國", "法兰克福", "法蘭克福", "柏林", "慕尼黑", "germany", "frankfurt", "berlin"}, []string{"de", "deu", "fra"}, nil, nil},
		{"FR", []string{"🇫🇷", "法国", "法國", "巴黎", "马赛", "france", "paris"}, []string{"fr", "cdg", "mrs"}, nil, nil},
		{"NL", []string{"🇳🇱", "荷兰", "荷蘭", "阿姆斯特丹", "netherlands", "amsterdam"}, []string{"nl", "nld", "ams"}, nil, nil},
		{"CA", []string{"🇨🇦", "加拿大", "多伦多", "温哥华", "蒙特利尔", "canada", "toronto", "vancouver", "montreal"}, []string{"ca", "can", "yvr", "yyz", "yul"}, nil, nil},
		{"AU", []string{"🇦🇺", "澳大利亚", "澳洲", "悉尼", "墨尔本", "australia", "sydney", "melbourne"}, []string{"au", "aus", "syd", "mel"}, nil, nil},
		{"IN", []string{"🇮🇳", "印度", "孟买", "班加罗尔", "新德里", "india", "mumbai", "bangalore", "delhi"}, []string{"ind", "bom", "del"}, []string{"IN"}, nil},
		{"RU", []string{"🇷🇺", "俄罗斯", "俄羅斯", "莫斯科", "圣彼得堡", "伯力", "russia", "moscow"}, []string{"ru", "rus", "mow", "svo"}, nil, nil},
		{"TR", []string{"🇹🇷", "土耳其", "伊斯坦布尔", "turkey", "istanbul"}, []string{"tr", "tur", "ist"}, nil, nil},
		{"BR", []string{"🇧🇷", "巴西", "圣保罗", "brazil", "sao paulo"}, []string{"br", "bra", "gru"}, nil, nil},
		{"AR", []string{"🇦🇷", "阿根廷", "布宜诺斯艾利斯", "argentina", "buenos aires"}, []string{"ar", "arg", "eze"}, nil, nil},
		{"MY", []string{"🇲🇾", "马来西亚", "馬來西亞", "吉隆坡", "malaysia", "kuala lumpur"}, []string{"mys", "kul"}, []string{"MY"}, nil},
		{"TH", []string{"🇹🇭", "泰国", "泰國", "曼谷", "thailand", "bangkok"}, []string{"th", "tha", "bkk"}, nil, nil},
		{"VN", []string{"🇻🇳", "越南", "胡志明", "河内", "vietnam", "hanoi"}, []string{"vn", "vnm", "sgn", "han"}, nil, nil},
		{"PH", []string{"🇵🇭", "菲律宾", "菲律賓", "马尼拉", "philippines", "manila"}, []string{"ph", "phl", "mnl"}, nil, nil},
		{"ID", []string{"🇮🇩", "印度尼西亚", "印尼", "雅加达", "indonesia", "jakarta"}, []string{"idn", "cgk"}, []string{"ID"}, nil},
		{"CH", []string{"🇨🇭", "瑞士", "苏黎世", "日内瓦", "switzerland", "zurich"}, []string{"ch", "che", "zrh"}, nil, nil},
		{"SE", []string{"🇸🇪", "瑞典", "斯德哥尔摩", "sweden", "stockholm"}, []string{"se", "swe", "arn"}, nil, nil},
		{"IT", []string{"🇮🇹", "意大利", "米兰", "罗马", "italy", "milan", "rome"}, []string{"ita", "mxp"}, []string{"IT"}, nil},
		{"ES", []string{"🇪🇸", "西班牙", "马德里", "巴塞罗那", "spain", "madrid", "barcelona"}, []string{"es", "esp", "mad", "bcn"}, nil, nil},
		{"PL", []string{"🇵🇱", "波兰", "华沙", "poland", "warsaw"}, []string{"pl", "pol", "waw"}, nil, nil},
		{"IE", []string{"🇮🇪", "爱尔兰", "都柏林", "ireland", "dublin"}, []string{"ie", "irl", "dub"}, nil, nil},
		{"AE", []string{"🇦🇪", "阿联酋", "迪拜", "dubai", "united arab emirates"}, []string{"ae", "uae", "dxb"}, nil, nil},
		{"ZA", []string{"🇿🇦", "南非", "约翰内斯堡", "south africa", "johannesburg"}, []string{"za", "zaf", "jnb"}, nil, nil},
		// Europe (placed before OM so "romania" does not match "oman")
		{"NO", []string{"🇳🇴", "挪威", "奥斯陆", "norway", "oslo"}, []string{"nor", "osl"}, []string{"NO"}, nil},
		{"FI", []string{"🇫🇮", "芬兰", "赫尔辛基", "finland", "helsinki"}, []string{"fi", "fin", "hel"}, nil, nil},
		{"DK", []string{"🇩🇰", "丹麦", "哥本哈根", "denmark", "copenhagen"}, []string{"dk", "dnk", "cph"}, nil, nil},
		{"AT", []string{"🇦🇹", "奥地利", "维也纳", "austria", "vienna"}, []string{"aut", "vie"}, []string{"AT"}, nil},
		{"BE", []string{"🇧🇪", "比利时", "布鲁塞尔", "belgium", "brussels"}, []string{"bel", "bru"}, []string{"BE"}, nil},
		{"PT", []string{"🇵🇹", "葡萄牙", "里斯本", "portugal", "lisbon"}, []string{"pt", "prt", "lis"}, nil, nil},
		{"GR", []string{"🇬🇷", "希腊", "雅典", "greece", "athens"}, []string{"gr", "grc", "ath"}, nil, nil},
		{"CZ", []string{"🇨🇿", "捷克", "布拉格", "czech republic", "czechia", "czech", "prague"}, []string{"cz", "cze", "prg"}, nil, nil},
		{"HU", []string{"🇭🇺", "匈牙利", "布达佩斯", "hungary", "budapest"}, []string{"hu", "hun", "bud"}, nil, nil},
		{"RO", []string{"🇷🇴", "罗马尼亚", "布加勒斯特", "romania", "bucharest"}, []string{"ro", "rou", "otp"}, nil, nil},
		{"UA", []string{"🇺🇦", "乌克兰", "基辅", "ukraine", "kyiv", "kiev"}, []string{"ua", "ukr", "kbp", "iev"}, nil, nil},
		{"IS", []string{"🇮🇸", "冰岛", "雷克雅未克", "iceland", "reykjavik"}, []string{"isl", "kef"}, []string{"IS"}, nil},
		{"LU", []string{"🇱🇺", "卢森堡", "luxembourg"}, []string{"lu", "lux"}, nil, nil},
		{"BG", []string{"🇧🇬", "保加利亚", "索菲亚", "bulgaria", "sofia"}, []string{"bg", "bgr", "sof"}, nil, nil},
		{"RS", []string{"🇷🇸", "塞尔维亚", "贝尔格莱德", "serbia", "belgrade"}, []string{"rs", "srb", "beg"}, nil, nil},
		{"HR", []string{"🇭🇷", "克罗地亚", "萨格勒布", "croatia", "zagreb"}, []string{"hr", "hrv", "zag"}, nil, nil},
		{"SK", []string{"🇸🇰", "斯洛伐克", "布拉迪斯拉发", "slovakia", "bratislava"}, []string{"sk", "svk", "bts"}, nil, nil},
		{"SI", []string{"🇸🇮", "斯洛文尼亚", "卢布尔雅那", "slovenia", "ljubljana"}, []string{"svn", "lju"}, []string{"SI"}, nil},
		{"LT", []string{"🇱🇹", "立陶宛", "维尔纽斯", "lithuania", "vilnius"}, []string{"lt", "ltu", "vno"}, nil, nil},
		{"LV", []string{"🇱🇻", "拉脱维亚", "里加", "latvia", "riga"}, []string{"lv", "lva", "rix"}, nil, nil},
		{"EE", []string{"🇪🇪", "爱沙尼亚", "塔林", "estonia", "tallinn"}, []string{"ee", "est", "tll"}, nil, nil},
		{"MD", []string{"🇲🇩", "摩尔多瓦", "基希讷乌", "moldova", "chisinau"}, []string{"md", "mda", "kiv"}, nil, nil},
		{"BY", []string{"🇧🇾", "白俄罗斯", "明斯克", "belarus", "minsk"}, []string{"blr", "msq"}, []string{"BY"}, nil},
		{"AL", []string{"🇦🇱", "阿尔巴尼亚", "地拉那", "albania", "tirana"}, []string{"alb", "tia"}, []string{"AL"}, nil},
		{"CY", []string{"🇨🇾", "塞浦路斯", "尼科西亚", "cyprus", "nicosia"}, []string{"cy", "cyp", "lca"}, nil, nil},
		{"MT", []string{"🇲🇹", "马耳他", "瓦莱塔", "malta", "valletta"}, []string{"mt", "mlt", "mla"}, nil, nil},
		// Asia & Middle East
		{"MM", []string{"🇲🇲", "缅甸", "仰光", "myanmar", "burma", "yangon"}, []string{"mm", "mmr", "rgn"}, nil, nil},
		{"KH", []string{"🇰🇭", "柬埔寨", "金边", "cambodia", "phnom penh"}, []string{"kh", "khm", "pnh"}, nil, nil},
		{"NP", []string{"🇳🇵", "尼泊尔", "加德满都", "nepal", "kathmandu"}, []string{"np", "npl", "ktm"}, nil, nil},
		{"BD", []string{"🇧🇩", "孟加拉", "达卡", "bangladesh", "dhaka"}, []string{"bd", "bgd", "dac"}, nil, nil},
		{"PK", []string{"🇵🇰", "巴基斯坦", "伊斯兰堡", "卡拉奇", "pakistan", "islamabad", "karachi", "lahore"}, []string{"pk", "pak", "khi", "isb", "lhe"}, nil, nil},
		{"SA", []string{"🇸🇦", "沙特", "利雅得", "吉达", "saudi arabia", "saudi", "riyadh", "jeddah"}, []string{"sa", "sau", "ruh", "jed"}, nil, nil},
		{"IL", []string{"🇮🇱", "以色列", "特拉维夫", "耶路撒冷", "israel", "tel aviv", "jerusalem"}, []string{"il", "isr", "tlv"}, nil, nil},
		{"IQ", []string{"🇮🇶", "伊拉克", "巴格达", "iraq", "baghdad"}, []string{"iq", "irq", "bgw"}, nil, nil},
		{"BH", []string{"🇧🇭", "巴林", "麦纳麦", "bahrain", "manama"}, []string{"bh", "bhr", "bah"}, nil, nil},
		{"OM", []string{"🇴🇲", "阿曼", "马斯喀特", "oman", "muscat"}, []string{"omn", "mct"}, []string{"OM"}, nil},
		{"QA", []string{"🇶🇦", "卡塔尔", "多哈", "qatar", "doha"}, []string{"qa", "qat", "doh"}, nil, nil},
		{"LA", []string{"🇱🇦", "老挝", "万象", "laos", "vientiane"}, []string{"lao", "vte"}, []string{"LA"}, nil},
		{"MN", []string{"🇲🇳", "蒙古", "乌兰巴托", "mongolia", "ulaanbaatar"}, []string{"mn", "mng", "uln"}, nil, nil},
		{"KZ", []string{"🇰🇿", "哈萨克斯坦", "阿拉木图", "阿斯塔纳", "kazakhstan", "almaty", "astana"}, []string{"kz", "kaz", "ala", "nqz"}, nil, nil},
		{"UZ", []string{"🇺🇿", "乌兹别克斯坦", "塔什干", "uzbekistan", "tashkent"}, []string{"uz", "uzb", "tas"}, nil, nil},
		{"KW", []string{"🇰🇼", "科威特", "kuwait"}, []string{"kw", "kwt", "kwi"}, nil, nil},
		{"JO", []string{"🇯🇴", "约旦", "安曼", "jordan", "amman"}, []string{"jo", "jor", "amm"}, nil, nil},
		{"LK", []string{"🇱🇰", "斯里兰卡", "科伦坡", "sri lanka", "colombo"}, []string{"lk", "lka", "cmb"}, nil, nil},
		{"AM", []string{"🇦🇲", "亚美尼亚", "埃里温", "armenia", "yerevan"}, []string{"arm", "evn"}, []string{"AM"}, nil},
		{"GE", []string{"🇬🇪", "格鲁吉亚", "第比利斯", "georgia", "tbilisi"}, []string{"ge", "geo", "tbs"}, nil, nil},
		{"AZ", []string{"🇦🇿", "阿塞拜疆", "巴库", "azerbaijan", "baku"}, []string{"az", "aze", "gyd"}, nil, nil},
		// Africa
		{"EG", []string{"🇪🇬", "埃及", "开罗", "egypt", "cairo"}, []string{"eg", "egy", "cai"}, nil, nil},
		{"NG", []string{"🇳🇬", "尼日利亚", "拉各斯", "nigeria", "lagos"}, []string{"ng", "nga", "los", "abv"}, nil, nil},
		{"KE", []string{"🇰🇪", "肯尼亚", "内罗毕", "kenya", "nairobi"}, []string{"ke", "ken", "nbo"}, nil, nil},
		{"MA", []string{"🇲🇦", "摩洛哥", "卡萨布兰卡", "morocco", "casablanca"}, []string{"mar", "cmn"}, []string{"MA"}, nil},
		{"DZ", []string{"🇩🇿", "阿尔及利亚", "阿尔及尔", "algeria", "algiers"}, []string{"dz", "dza", "alg"}, nil, nil},
		{"TN", []string{"🇹🇳", "突尼斯", "tunisia", "tunis"}, []string{"tn", "tun"}, nil, nil},
		{"GH", []string{"🇬🇭", "加纳", "阿克拉", "ghana", "accra"}, []string{"gh", "gha", "acc"}, nil, nil},
		{"ET", []string{"🇪🇹", "埃塞俄比亚", "亚的斯亚贝巴", "ethiopia", "addis ababa"}, []string{"eth", "add"}, []string{"ET"}, nil},
		{"TZ", []string{"🇹🇿", "坦桑尼亚", "达累斯萨拉姆", "tanzania"}, []string{"tz", "tza", "dar"}, nil, nil},
		{"MU", []string{"🇲🇺", "毛里求斯", "mauritius"}, []string{"mu", "mus", "mru"}, nil, nil},
		{"AO", []string{"🇦🇴", "安哥拉", "罗安达", "angola", "luanda"}, []string{"ao", "ago", "lad"}, nil, nil},
		// Americas & Oceania
		{"MX", []string{"🇲🇽", "墨西哥", "mexico"}, []string{"mx", "mex"}, nil, nil},
		{"CL", []string{"🇨🇱", "智利", "圣地亚哥", "chile", "santiago"}, []string{"cl", "chl", "scl"}, nil, nil},
		{"CO", []string{"🇨🇴", "哥伦比亚", "波哥大", "colombia", "bogota"}, []string{"col", "bog"}, []string{"CO"}, nil},
		{"PE", []string{"🇵🇪", "秘鲁", "利马", "peru", "lima"}, []string{"pe", "per", "lim"}, nil, nil},
		{"EC", []string{"🇪🇨", "厄瓜多尔", "基多", "瓜亚基尔", "ecuador", "quito", "guayaquil"}, []string{"ec", "ecu", "uio", "gye"}, nil, nil},
		{"NZ", []string{"🇳🇿", "新西兰", "奥克兰", "new zealand", "auckland"}, []string{"nz", "nzl", "akl"}, nil, nil},
	}

	for _, rr := range rawRules {
		r := rule{
			info:       infoByCode[rr.code],
			substrings: rr.subs,
		}
		for _, w := range rr.words {
			// Match token separated by non-letters (allowing digits next to letters like HK01, US1, JP-2)
			pat := regexp.MustCompile(`(?i)(?:^|[^a-zA-Z])` + regexp.QuoteMeta(w) + `(?:$|[^a-zA-Z])`)
			r.wordPatterns = append(r.wordPatterns, pat)
		}
		for _, uw := range rr.upperWords {
			// Case-sensitive uppercase token to avoid matching common English words ("in", "my", "it", "id")
			pat := regexp.MustCompile(`(?:^|[^a-zA-Z])` + regexp.QuoteMeta(uw) + `(?:$|[^a-zA-Z])`)
			r.wordPatterns = append(r.wordPatterns, pat)
		}
		for _, ep := range rr.extraPatterns {
			r.wordPatterns = append(r.wordPatterns, regexp.MustCompile(ep))
		}
		rules = append(rules, r)
	}
}

// Catalog returns all supported region metadata entries.
func Catalog() []Info {
	out := make([]Info, len(catalog))
	copy(out, catalog)
	return out
}

// Lookup returns metadata for a region ISO code.
func Lookup(code string) (Info, bool) {
	info, ok := infoByCode[strings.ToUpper(strings.TrimSpace(code))]
	return info, ok
}

var bracketRegionPrefixRe = regexp.MustCompile(`^\s*\[([^\]]+)\]\s*`)

// NormalizeBracketRegionPrefix replaces a leading "[Region] " tag with the region's Flag emoji
// when the bracketed tag resolves to a known region (non-OTHER). Non-region tags or names
// without a leading bracket tag are returned unchanged.
func NormalizeBracketRegionPrefix(name string) string {
	loc := bracketRegionPrefixRe.FindStringSubmatchIndex(name)
	if loc == nil {
		return name
	}
	tag := name[loc[2]:loc[3]]
	code := Detect(tag)
	if code == "" || code == "OTHER" {
		return name
	}
	info, ok := Lookup(code)
	if !ok || info.Flag == "" {
		return name
	}
	return info.Flag + name[loc[1]:]
}

// Detect identifies an ISO region code from a node name (and optionally server hostname).
// Returns "OTHER" if no region can be matched.
func Detect(name string, server ...string) string {
	if code := matchText(name); code != "" {
		return code
	}
	for _, s := range server {
		if code := matchText(s); code != "" {
			return code
		}
	}
	return "OTHER"
}

func matchText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)

	// Pass 1: Flag emoji or explicit Chinese / full English substring match
	for _, r := range rules {
		for _, sub := range r.substrings {
			if strings.Contains(lower, sub) || strings.Contains(trimmed, sub) {
				return r.info.Code
			}
		}
	}

	// Pass 2: ISO / IATA code word-boundary match
	for _, r := range rules {
		for _, pat := range r.wordPatterns {
			if pat.MatchString(trimmed) {
				return r.info.Code
			}
		}
	}
	return ""
}
