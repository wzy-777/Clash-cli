// Package i18n resolves the terminal client's language and translates UI text.
package i18n

import (
	"os"
	"strings"
)

type Language string

const (
	English  Language = "en"
	Chinese  Language = "zh"
	Japanese Language = "ja"
	Russian  Language = "ru"
	French   Language = "fr"
	Spanish  Language = "es"
	Korean   Language = "ko"
)

// Resolve falls back to the environment for auto and unknown settings.
func Resolve(setting string) Language {
	if language, ok := ParseLanguage(setting); ok {
		return language
	}
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		value := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
		if value == "" {
			continue
		}
		if language, ok := ParseLanguage(value); ok {
			return language
		}
		if value != "c" && value != "posix" {
			return English
		}
	}
	return English
}

// ParseLanguage accepts codes with an optional region and encoding, or an English name.
func ParseLanguage(setting string) (Language, bool) {
	switch normalizeLocale(setting) {
	case "english":
		return English, true
	case "chinese":
		return Chinese, true
	case "japanese":
		return Japanese, true
	case "russian":
		return Russian, true
	case "french":
		return French, true
	case "spanish":
		return Spanish, true
	case "korean":
		return Korean, true
	}
	switch localeBase(setting) {
	case "en":
		return English, true
	case "zh":
		return Chinese, true
	case "ja":
		return Japanese, true
	case "ru":
		return Russian, true
	case "fr":
		return French, true
	case "es":
		return Spanish, true
	case "ko":
		return Korean, true
	}
	return "", false
}

func normalizeLocale(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if index := strings.IndexAny(value, ".@"); index >= 0 {
		value = value[:index]
	}
	return strings.ReplaceAll(value, "-", "_")
}

func localeBase(value string) string {
	value = normalizeLocale(value)
	if index := strings.IndexByte(value, '_'); index >= 0 {
		return value[:index]
	}
	return value
}

func T(language Language, text string) string {
	if catalog, ok := catalogs[language]; ok {
		if translated, ok := catalog[text]; ok {
			return translated
		}
	}
	return text
}

var chinese = map[string]string{
	"Dash":     "概览",
	"Proxies":  "代理",
	"Conns":    "连接",
	"Logs":     "日志",
	"Profiles": "配置",
	"Settings": "设置",
	"DNS":      "DNS",
	"Rules":    "规则",
	"IP":       "IP",

	"running": "运行中",
	"stopped": "已停止",
	"profile": "配置",
	"mode":    "模式",
	"none":    "无",

	" Overview":           " 总览",
	" Groups":             " 代理组",
	" Nodes":              " 节点",
	" Connections":        " 连接",
	" Settings":           " 设置",
	" Profiles":           " 配置",
	" Rules":              " 规则",
	" IP quality":         " IP 质量",
	" Services":           " 服务",
	" New custom profile": " 新建自定义配置",
	" Import profile":     " 导入配置",
	" Edit ":              " 编辑 ",

	"PEAK":     "峰值",
	"OUTBOUND": "出口",
	"STATUS":   "状态",
	"PROFILE":  "配置",
	"LISTEN":   "监听",
	"MODE":     "模式",
	"LOG":      "日志",
	"SYSTEM":   "系统代理",
	"TRAFFIC":  "当前流量",
	"TOTAL":    "总流量",
	"MEMORY":   "内存",
	"DATA":     "数据目录",
	"NAME":     "名称",
	"DELAY":    "延迟",
	"HOST":     "主机",
	"NET":      "网络",
	"CHAIN":    "链路",
	"UP":       "上传",
	"DOWN":     "下载",
	"RULE":     "规则",
	"SERVICE":  "服务",
	"REGION":   "区域",
	"target":   "目标",
	"source":   "来源",
	"body":     "内容",
	"delay":    "延迟",
	"chains":   "链路",

	"Mixed port":       "混合端口",
	"Mode":             "模式",
	"Log level":        "日志级别",
	"Allow LAN":        "允许局域网",
	"IPv6":             "IPv6",
	"TUN":              "TUN",
	"TUN stack":        "TUN 栈",
	"System proxy":     "系统代理",
	"Test URL":         "测速地址",
	"Delay timeout":    "测速超时",
	"Skip cert verify": "跳过证书校验",
	"Auto update":      "自动更新",
	"Update interval":  "更新间隔",
	"Auto start":       "开机自启",
	"WebDAV backup":    "WebDAV 备份",
	"WebDAV interval":  "WebDAV 间隔",
	"Serve dashboard":  "提供网页面板",
	"Language":         "语言",
	"Hide IP":          "隐藏 IP",
	"Services":         "服务",
	"Filter proxies":   "过滤代理",
	"  enter apply · esc clear · matches names and types": "  enter 应用 · esc 清除 · 匹配名称和类型",
	"Memory details":                       "内存详情",
	"RSS":                                  "常驻内存",
	"Heap in use":                          "堆使用",
	"Heap idle":                            "堆空闲",
	"Stack in use":                         "栈使用",
	"Runtime other":                        "运行时其他",
	"memory released":                      "内存已释放",
	"  r release memory · esc close":       "  r 释放内存 · esc 关闭",
	"Manage services":                      "管理服务",
	"  space toggle · J/K move · esc save": "  空格 切换 · J/K 移动 · esc 保存",
	"checking...":                          "检测中...",
	"Country":                              "国家",
	"Type":                                 "类型",
	"Level":                                "等级",
	"Org":                                  "组织",
	"ASN":                                  "ASN",
	"Flags":                                "标记",
	"Source":                               "来源",
	"Delay":                                "延迟",
	"Chains":                               "链路",
	"quality":                              "质量",
	"chain":                                "链路",
	"hits":                                 "命中",
	"ROUTE":                                "路由",
	"pin":                                  "置顶",
	"Find process":                         "查找进程",
	"Close on change":                      "切换后关闭连接",
	"Only statistics":                      "仅统计代理流量",
	"Changes are saved immediately; a running Core is reloaded.":             "修改立即保存；运行中的 Core 会重新加载。",
	"TUN uses the privileged helper; check it with: clash-cli helper status": "TUN 使用特权 helper；可用 clash-cli helper status 检查。",

	"No proxy groups loaded. Start the core with a profile that defines proxy groups.": "没有代理组。请启动带代理组的配置。",
	"No active connections.": "没有活动连接。",
	"No logs yet.":           "暂无日志。",
	"No profiles yet. Press i to import a subscription, or c to create a custom profile.": "暂无配置。按 i 导入订阅，按 c 创建自定义配置。",
	"no nodes": "没有节点",
	"press c to check streaming and AI services through the selected proxy": "按 c 通过所选代理检测流媒体和 AI 服务",
	"enter checks the outbound IP of the selected proxy":                    "按 enter 检测所选代理的出口 IP",
	"Press s to start the core":                                             "按 s 启动 Core",
	"· i import a profile":                                                  "· i 导入配置",

	"  enter import · esc cancel":                      "  enter 导入 · esc 取消",
	"  enter create · esc cancel":                      "  enter 创建 · esc 取消",
	"  enter save · esc cancel":                        "  enter 保存 · esc 取消",
	"  Enter a subscription URL or a local YAML path:": "  输入订阅 URL 或本地 YAML 路径：",
	"  Name for the structured profile:":               "  自定义配置名称：",

	" ↑↓ page · enter open · s start/stop · p proxy · i import · ? help · q quit": " ↑↓ 页面 · enter 打开 · s 启动/停止 · p 系统代理 · i 导入 · ? 帮助 · q 退出",
	" esc menu ·":   " esc 菜单 ·",
	" ←/esc menu ·": " ←/esc 菜单 ·",
	" 1-9 pages · tab next · s start/stop · p proxy · r reload · i import · ? help · q quit":                                " 1-9 页面 · tab 下一页 · s 启动/停止 · p 系统代理 · r 重载 · i 导入 · ? 帮助 · q 退出",
	" ←→ level · ↑↓ item · enter pin/select · t delay · T group · / search · S sort · f filter · J locate · a add · ? help": " ←→ 层级 · ↑↓ 选择 · enter 置顶/选中 · t 测速 · T 整组 · / 搜索 · S 排序 · f 过滤 · J 定位 · a 添加 · ? 帮助 · q 退出",
	" ↑↓ select · x close · X close all · ? help · q quit":                                                                  " ↑↓ 选择 · x 关闭 · X 全部关闭 · ? 帮助 · q 退出",
	" ↑↓ scroll · c clear · l level · f follow · ? help · q quit":                                                           " ↑↓ 滚动 · c 清空 · l 级别 · f 跟随 · ? 帮助 · q 退出",
	" ↑↓ scroll · c clear · f follow · e edit overrides · ? help · q quit":                                                  " ↑↓ 滚动 · c 清空 · f 跟随 · e 编辑覆盖 · ? 帮助 · q 退出",
	" ↑↓ scroll · c clear · f follow · ? help · q quit":                                                                     " ↑↓ 滚动 · c 清空 · f 跟随 · ? 帮助 · q 退出",
	" enter activate · e edit · i import · u update · d delete · ? help · q quit":                                           " enter 激活 · e 编辑 · i 导入 · u 更新 · d 删除 · ? 帮助 · q 退出",
	" ↑↓ select · ←→/enter change · ? help · q quit":                                                                        " ↑↓ 选择 · ←→/enter 修改 · ? 帮助 · q 退出",
	" ↑↓ select · g/G first/last · ? help · q quit":                                                                         " ↑↓ 选择 · g/G 首/尾 · ? 帮助 · q 退出",
	" enter outbound IP · c services · ↑↓ scroll · ? help · q quit":                                                         " enter 出口 IP · c 服务检测 · ↑↓ 滚动 · ? 帮助 · q 退出",
	" ↑↓ select · enter change · p proxy · ? help · q quit":                                                                 " ↑↓ 选择 · enter 修改 · p 系统代理 · ? 帮助 · q 退出",
	" ↑↓ select · p proxy · ? help · q quit":                                                                                " ↑↓ 选择 · p 系统代理 · ? 帮助 · q 退出",
	"Press i to import a subscription, or c to create a custom profile.":                                                    "按 i 导入订阅，按 c 创建自定义配置。",

	"Navigation": "导航",
	"  1-9 / tab / shift+tab   jump to a page":                         "  1-9 / tab / shift+tab   跳转页面",
	"  ↑ ↓ / j k               menu: switch page":                      "  ↑ ↓ / j k               菜单：切换页面",
	"  enter / →               open the page / next level":             "  enter / →               打开页面 / 下一层",
	"  ←                       back one level (menu from a list page)": "  ←                       返回上一层（列表页回到菜单）",
	"  esc                     back to the menu":                       "  esc                     返回菜单",
	"  ↑ ↓ / j k               move selection inside a page":           "  ↑ ↓ / j k               页面内移动选择",
	"  ← → / h l               adjust a setting (Settings page)":       "  ← → / h l               调整设置项（设置页）",
	"  ? / esc                 close this help":                        "  ? / esc                 关闭帮助",
	"Dashboard": "概览",
	"  enter / →               focus the overview rows": "  enter / →               进入概览行",
	"  ↑ ↓ / j k               select a row":            "  ↑ ↓ / j k               选择一行",
	"  enter                   change the selected row": "  enter                   修改选中行",
	"Core":                                   "Core",
	"  s                       start / stop": "  s                       启动 / 停止",
	"  p                       system proxy on / off":        "  p                       系统代理开 / 关",
	"  r                       reload active profile":        "  r                       重载当前配置",
	"  i                       import profile (URL or file)": "  i                       导入配置（URL 或文件）",
	"  b                       upload a WebDAV backup":       "  b                       上传 WebDAV 备份",
	"  ← → / h l               menu / groups / nodes level":  "  ← → / h l               菜单 / 代理组 / 节点层级",
	"  ↑ ↓ / j k               select group or node":         "  ↑ ↓ / j k               选择代理组或节点",
	"  enter                   open nodes / select node":     "  enter                   进入节点 / 选中节点",
	"  t / T                   test node / group":            "  t / T                   节点 / 整组测速",
	"Connections": "连接",
	"  x / X                   close selected / all":   "  x / X                   关闭选中 / 全部",
	"  c / l / f               clear / level / follow": "  c / l / f               清空 / 级别 / 跟随",
	"IP quality": "IP 质量",
	"  enter                   check outbound IP":                       "  enter                   检测出口 IP",
	"  c                       check streaming services":                "  c                       检测流媒体服务",
	"  ↑ ↓ / j k               scroll services":                         "  ↑ ↓ / j k               滚动服务",
	"  ↑ ↓ / j k               scroll":                                  "  ↑ ↓ / j k               滚动",
	"  c / f                   clear / follow":                          "  c / f                   清空 / 跟随",
	"  e                       edit the active profile's DNS overrides": "  e                       编辑当前配置的 DNS 覆盖",
	"  g / G                   first / last":                            "  g / G                   首 / 尾",
	"  enter / e / u / d       activate / edit / update / delete":       "  enter / e / u / d       激活 / 编辑 / 更新 / 删除",
	"  c                       create a custom profile":                 "  c                       创建自定义配置",
	"  ↑ ↓ / j k               select setting":                          "  ↑ ↓ / j k               选择设置",
	"  ← → / enter             change / edit":                           "  ← → / enter             修改 / 编辑",

	"on":                  "开",
	"off":                 "关",
	"custom":              "自定义",
	"local":               "本地",
	"Overview":            "总览",
	"Nodes":               "节点",
	"Edit":                "编辑",
	"Help":                "帮助",
	"level":               "级别",
	"follow":              "跟随",
	"total":               "总计",
	"cached":              "缓存",
	"failed":              "失败",
	"DNS Queries":         "DNS 查询",
	"No DNS queries yet.": "暂无 DNS 查询。",
	"No rules loaded. Activate a profile that defines a rules block.": "没有规则。请激活包含规则的配置。",
	"TYPE":                    "类型",
	"PAYLOAD":                 "内容",
	"TARGET":                  "目标",
	"%d rules":                "%d 条规则",
	"current route":           "当前路由",
	"checked":                 "检测于",
	"outbound IP":             "出口 IP",
	"Delay timeout (ms)":      "测速超时（毫秒）",
	"Update interval (hours)": "更新间隔（小时）",
	"WebDAV interval (hours)": "WebDAV 间隔（小时）",
	"s stop · r reload · i import · 2 proxies · 3 connections · 4 logs": "s 停止 · r 重载 · i 导入 · 2 代理 · 3 连接 · 4 日志",
	"i import a profile": "i 导入配置",
	"%d connections":     "%d 个连接",

	"TIME":                           "时间",
	"DOMAIN":                         "域名",
	"INITIATOR":                      "发起者",
	"UPSTREAM":                       "上游",
	"DELAY/STATUS":                   "延迟/状态",
	"%d queries":                     "%d 条查询",
	"  q / ctrl+c / ctrl+d     quit": "  q / ctrl+c / ctrl+d     退出",

	"Clash CLI disclaimer": "Clash CLI 免责声明",
	`Before using Clash CLI ("the Software"), read this statement carefully. Continuing means you have read and understood it. If you do not agree, exit now.`:                                                                                     "在使用 Clash CLI（以下简称“本软件”）前，请仔细阅读本声明。继续使用表示你已阅读并理解本声明；如不同意，请立即退出。",
	"Clash CLI is an open-source network proxy client built on the Clash.Meta (mihomo) core. It provides local configuration and routing tools only, and no proxy server, node, subscription, or network access service.":                          "本软件是基于 Clash.Meta（mihomo）内核的开源网络代理客户端，仅提供本地配置与分流工具，不提供任何代理服务器、节点、订阅或网络接入服务。",
	"You are responsible for complying with the law where you live and for everything you do with the Software. Subscriptions, configurations, rule sets, scripts, and external links come from third parties and are not reviewed or guaranteed.": "你须自行遵守所在国家或地区的法律法规，并对使用本软件的全部行为负责。订阅、配置、规则集、脚本及外部链接由第三方提供，未经过审查或担保。",
	"The Software is provided as is, without warranty. It does not collect or upload your subscription URLs, node details, configurations, visited sites, connection records, traffic content, or logs.":                                           "本软件按“现状”提供，不附带任何担保。本软件不会收集或上传你的订阅地址、节点信息、配置内容、访问的网站、连接记录、流量内容和日志。",
	"The Software is licensed under GPL-3.0. This statement adds no term beyond that license and does not limit the rights it grants you.":                                                                                                         "本软件以 GPL-3.0 协议开源。本声明不是该协议之外的附加条款，也不限制该协议授予你的任何权利。",
	"Type \"agree\" and press Enter to accept, or press Enter to exit: ": "输入 \"agree\" 并按回车表示同意，直接按回车退出：",
	"Scripts": "脚本",
	"No scripts yet. Press a to create a script.": "暂无脚本。按 a 创建脚本。",
	"Script label:": "脚本名称：",
	" ↑↓ select · enter use · a add · e edit · u update · d delete · c clear · esc close": " ↑↓ 选择 · enter 使用 · a 添加 · e 编辑 · u 更新 · d 删除 · c 清除 · esc 关闭",
	"extend":             "扩展",
	"script":             "脚本",
	"standard":           "标准",
	"no script selected": "未选择脚本",
	"%d scripts":         "%d 个脚本",
	"script label":       "脚本名称",
	" enter activate · e edit · P preview · i import · l/L share link · u update · d delete · x scripts · ? help · q quit": " enter 激活 · e 编辑 · P 预览 · i 导入 · l/L 分享链接 · u 更新 · d 删除 · x 脚本 · ? 帮助 · q 退出",
	"available":          "可用",
	"unavailable":        "不可用",
	"restricted":         "受限",
	"disallowed-isp":     "ISP 不允许",
	"blocked":            "屏蔽",
	"unsupported-region": "区域不支持",
	"originals-only":     "仅原创",
	"coming-soon":        "即将上线",
	"timeout":            "超时",

	"PROC":                              "进程",
	"DUR":                               "时长",
	"↑/S":                               "↑/秒",
	"↓/S":                               "↓/秒",
	"RESULT":                            "结果",
	"feed":                              "视图",
	"Live":                              "实时",
	"Recent":                            "最近",
	"shown":                             "显示",
	"group":                             "分组",
	"sort":                              "排序",
	"search":                            "搜索",
	"all":                               "全部",
	"levels":                            "级别",
	"Network":                           "网络",
	"Rule":                              "规则",
	"App":                               "应用",
	"Proxy":                             "代理",
	"None":                              "无",
	"Host":                              "主机",
	"Exit":                              "出口",
	"Start":                             "开始时间",
	"Process":                           "进程",
	"Chain":                             "链路",
	"Upload":                            "上传",
	"Download":                          "下载",
	"Duration":                          "时长",
	"Upload/s":                          "上传/秒",
	"Download/s":                        "下载/秒",
	"No recent requests.":               "暂无最近请求。",
	"No connections match the filter.":  "没有符合筛选条件的连接。",
	"No DNS queries match the filter.":  "没有符合筛选条件的 DNS 查询。",
	"No logs match the filter.":         "没有符合筛选条件的日志。",
	"closed requests keep their totals": "已关闭的请求保留流量统计",
	"conn_search":                       "搜索连接",
	"dns_search":                        "搜索 DNS 查询",
	"log_search":                        "搜索日志",
	"  enter search · esc cancel":       "  enter 搜索 · esc 取消",
	"Filter connections":                "筛选连接",
	"←→ facet · ↑↓ value · enter apply · c clear · esc close": "←→ 条件 · ↑↓ 值 · enter 应用 · c 清除 · esc 关闭",
	"Sort connections":                                "连接排序",
	"↑↓ column · enter apply · esc close":             "↑↓ 列 · enter 应用 · esc 关闭",
	"Group connections":                               "连接分组",
	"↑↓ choice · enter apply · esc close":             "↑↓ 选项 · enter 应用 · esc 关闭",
	"enter on the current column flips the direction": "在当前列按 enter 切换方向",
	"Connection details":                              "连接详情",
	"NETWORK":                                         "网络",
	"PROCESS":                                         "进程",
	"UID":                                             "UID",
	"UPLOAD":                                          "上传",
	"DOWNLOAD":                                        "下载",
	"DURATION":                                        "时长",
	"SOURCE":                                          "来源",
	"DESTINATION":                                     "目标",
	"DEST GEOIP":                                      "目标 GeoIP",
	"DEST ASN":                                        "目标 ASN",
	"SOURCE GEOIP":                                    "来源 GeoIP",
	"SOURCE ASN":                                      "来源 ASN",
	"REMOTE DEST":                                     "远端目标",
	"SPECIAL PROXY":                                   "特殊代理",
	"SPECIAL RULES":                                   "特殊规则",
	"DNS MODE":                                        "DNS 模式",
	"PATH":                                            "路径",
	"h copy host · d copy destination · esc close": "h 复制主机 · d 复制目标 · esc 关闭",
	"Filter DNS":        "筛选 DNS",
	"DNS query details": "DNS 查询详情",
	"CACHE":             "缓存",
	"RCODE":             "响应码",
	"ERROR":             "错误",
	"Answers":           "应答",
	"esc close":         "esc 关闭",
	"Log levels":        "日志级别",
	"↑↓ level · enter toggle · a all · n default · esc close": "↑↓ 级别 · enter 切换 · a 全部 · n 默认 · esc 关闭",
	"Filters":                                "筛选器",
	"presets":                                "个预设",
	"Label":                                  "名称",
	"Regex":                                  "正则",
	"Add filter preset":                      "添加筛选预设",
	"Edit filter preset":                     "编辑筛选预设",
	"No filter presets. Press a to add one.": "暂无筛选预设。按 a 添加。",
	"filter label is empty":                  "筛选名称不能为空",
	"filter regex is empty":                  "筛选正则不能为空",
	"tab switch field · enter save · esc cancel":                                        "tab 切换字段 · enter 保存 · esc 取消",
	"esc close · a add · e edit · d delete · J/K move · i use in proxy filter · c copy": "esc 关闭 · a 添加 · e 编辑 · d 删除 · J/K 移动 · i 用于代理筛选 · c 复制",
}
