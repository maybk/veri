package textnorm

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFingerprintSyndicatedArticlesAndGuardrails(t *testing.T) {
	// 1. 跨站同稿转载（标点全半角差异 + 平台导语前缀差异）
	title1 := NormalizeTitleForDedup("星海数据库 3.0 正式发布，带来全新列式引擎", "技术快报")
	body1 := BuildTextFingerprint(`# 星海数据库 3.0 正式发布，带来全新列式引擎
2026-11-20 13:36:24 来源：开源观察
开源观察讯 11月20日，星海数据库社区正式发布 3.0 长期支持版本，核心引入向量化列式执行引擎与零拷贝查询通道。基准测试数据显示，在十亿级日志表聚合场景下，新版本的平均查询耗时降低约 62%，内存占用下降近一半。社区维护团队披露的架构说明显示，本次迭代同步重构了多副本一致性协议，支持毫秒级故障切换与跨可用区自动负载均衡。`)

	title2 := NormalizeTitleForDedup("星海数据库 3.0 正式发布，带来全新列式引擎", "云端周刊")
	body2 := BuildTextFingerprint(`问AI · 零拷贝查询通道如何降低分布式集群内存占用? 开源观察讯 11月20日,星海数据库社区正式发布 3.0 长期支持版本,核心引入向量化列式执行引擎与零拷贝查询通道。基准测试数据显示,在十亿级日志表聚合场景下,新版本的平均查询耗时降低约 62%,内存占用下降近一半。社区维护团队披露的架构说明显示,本次迭代同步重构了多副本一致性协议,支持毫秒级故障切换与跨可用区自动负载均衡。`)

	if !FingerprintsNearDuplicate(title1, body1, title2, body2) {
		t.Fatal("expected syndicated Chinese articles with punctuation/prefix differences to match as near-duplicates")
	}

	// 2. 同稿改标题（门户重起标题或重复拼接标题）仍通过正文强命中识别
	dupTitle := "星海数据库，最新基准、架构演进→ - 星海数据库，最新基准、架构演进→"
	if !IsDuplicatedTitle(dupTitle) {
		t.Fatalf("expected IsDuplicatedTitle(%q) = true", dupTitle)
	}
	if IsDuplicatedTitle("星海数据库，最新基准、架构演进") {
		t.Fatal("clean title should not be flagged as duplicated")
	}
	normDup := NormalizeTitleForDedup(dupTitle, "移动资讯")
	normOrig := NormalizeTitleForDedup("星海数据库，最新基准、架构演进", "开发日报")
	normPortal := NormalizeTitleForDedup("星海数据库，最新基准、架构演进→ - 科技头条", "科技头条")
	if !slices.Equal(normDup, normOrig) || !slices.Equal(normPortal, normOrig) {
		t.Fatalf("expected normalized titles to match: dup=%v orig=%v portal=%v", normDup, normOrig, normPortal)
	}

	rewrittenTitle := NormalizeTitleForDedup("速览！开源存储新引擎如何把查询延迟压低六成", "技术速递")
	if !FingerprintsNearDuplicate(title1, body1, rewrittenTitle, body2) {
		t.Fatal("expected verbatim body reprint with rewritten headline to match via body-only gate")
	}

	// 3. 同一事件独立报道（标题高度相似但正文独立撰写）严禁误杀！
	titleIndependent := NormalizeTitleForDedup("性能纪录刷新 星海数据库 3.0 正式发布，带来全新列式引擎", "系统工程报")
	bodyIndependent := BuildTextFingerprint(`星海数据库项目组于本周四公开 3.0 发行说明，重点聚焦于混合事务分析处理负载的稳定性改进。与此前版本相比，存储层采用分段压缩索引并移除了全局元数据锁瓶颈。不过维护者在升级指南中也提醒，旧版自定义插件需按新接口重新编译，集群滚动升级前建议先在预发环境完成回放校验；针对大规模冷热分层归档场景，官方还提供了独立的迁移工具与校验脚本。`)
	if FingerprintsNearDuplicate(title1, body1, titleIndependent, bodyIndependent) {
		t.Fatal("independent report on same event must NOT be collapsed as near-duplicate")
	}

	// 4. 英文技术报道带 Markdown 内链 vs 纯文本的同稿转载匹配
	enTitleA := NormalizeTitleForDedup("Cloud Foundation releases OpenMesh 4.2 with zero-copy routing - TechDaily", "TechDaily")
	enBodyA := BuildTextFingerprint("The [Cloud Foundation](https://techdaily.example/foundation) on Friday announced [OpenMesh 4.2](https://techdaily.example/openmesh), a major networking release introducing zero-copy packet routing and adaptive congestion control, enabling distributed services to cut tail latency across multi-region clusters while lowering memory overhead.")
	enTitleB := NormalizeTitleForDedup("Cloud Foundation releases OpenMesh 4.2 with zero-copy routing", "DevWire")
	enBodyB := BuildTextFingerprint("The Cloud Foundation on Friday announced OpenMesh 4.2, a major networking release introducing zero-copy packet routing and adaptive congestion control, enabling distributed services to cut tail latency across multi-region clusters while lowering memory overhead.")
	if !FingerprintsNearDuplicate(enTitleA, enBodyA, enTitleB, enBodyB) {
		t.Fatal("expected English syndicated article with inline markdown links to match plain-text copy")
	}

	// 5. 通用短标题（Quickstart / Release Notes）不同文档严禁误杀；极短/空正文严禁跨 URL 合并
	shortA := NormalizeTitleForDedup("Quickstart", "Go Docs")
	shortB := NormalizeTitleForDedup("Quickstart", "Rust Docs")
	docA := BuildTextFingerprint("Install the Go toolchain and initialize your first module with go mod init example.com/hello to build fast binaries.")
	docB := BuildTextFingerprint("Install rustup from the official installer and run cargo new hello_world to compile your first Rust crate cleanly.")
	if FingerprintsNearDuplicate(shortA, docA, shortB, docB) {
		t.Fatal("distinct Quickstart docs must never be collapsed")
	}
	stubA := BuildTextFingerprint("Short stub text.")
	stubB := BuildTextFingerprint("Short stub text.")
	if stubA.Matchable() || FingerprintsNearDuplicate(title1, stubA, title2, stubB) {
		t.Fatal("too-short stub bodies must never merge across different URLs")
	}

	// 6. 对抗性大量未闭合方括号与超长多字节 UTF-8 文本必须线性结束且不切碎 UTF-8 码点
	adversarial := strings.Repeat("[", 40000) + "](" + strings.Repeat("x", 1024)
	if fp := BuildTextFingerprint(adversarial); fp.Matchable() {
		t.Fatal("adversarial bracket noise should not become matchable")
	}
	clipped := trimUTF8Bytes(strings.Repeat("汉", 15000), maxFingerprintInputBytes)
	if len(clipped) > maxFingerprintInputBytes || !utf8.ValidString(clipped) {
		t.Fatalf("trimUTF8Bytes produced invalid UTF-8 or exceeded bound: len=%d valid=%v", len(clipped), utf8.ValidString(clipped))
	}
}

func TestFrontmatterTitleHygieneAndBodyStripping(t *testing.T) {
	// 1. 模拟上游收录 .shtml.md 导致的单行 YAML frontmatter + 全文灌入标题
	wsaDirty := "---title: 性能纪录刷新 星海数据库 3.0 正式发布source: 技术快讯datetime: 2026-11-20T18:26:1408:00importance: 0canonical_url: https://news.example.com/tech/2026-11-20/doc-1001.shtml--- 星海数据库项目组于周四发布 3.0 长期支持版本,核心引入列式引擎。"
	if got := CleanResultTitle(wsaDirty); got != "性能纪录刷新 星海数据库 3.0 正式发布" {
		t.Fatalf("expected clean extracted title from inline frontmatter, got %q", got)
	}
	if IsCleanResultTitle(wsaDirty) {
		t.Fatal("raw frontmatter dump must be rejected by IsCleanResultTitle")
	}

	// 2. 标准多行 YAML frontmatter（保留标题中的冒号与引号清洗）
	multiline := "---\ntitle: \"Understanding Open Source: A Guide\"\nsource: TechBlog\ndate: 2026-11-20\n---\nBody text here."
	if got := CleanResultTitle(multiline); got != "Understanding Open Source: A Guide" {
		t.Fatalf("expected multiline frontmatter title extraction, got %q", got)
	}

	// 3. 正常标题与连字符词（open-source / --- 装饰线）严禁误伤
	for _, untouched := range []string{
		"--- Breaking News ---",
		"Open-source: Complete Reference Guide",
		"Cloud Foundation announces general availability of distributed runtime 4.2, including zero-copy transport, maintainers’ long-term support policy, and multi-region failover",
	} {
		if got := CleanResultTitle(untouched); got != untouched {
			t.Fatalf("normal title %q was unexpectedly modified to %q", untouched, got)
		}
		if !IsCleanResultTitle(untouched) {
			t.Fatalf("legitimate headline %q should pass IsCleanResultTitle", untouched)
		}
	}

	// 4. 超长正文灌入（无 frontmatter 但 > 220 字符）应判定为非干净标题
	longDump := strings.Repeat("这是一段被误写入标题栏的正文内容，", 20)
	if IsCleanResultTitle(longDump) {
		t.Fatal("overlong body-dumped title should fail IsCleanResultTitle")
	}

	// 5. 正文开头 YAML frontmatter 剥离：保留正文高重合，不误剥普通 Markdown 分隔线
	bodyWithFM := "---\ntitle: 性能纪录刷新\nsource: 技术快讯\ndatetime: 2026-11-20\n---\n星海数据库项目组于周四发布 3.0 长期支持版本，核心引入向量化列式引擎与零拷贝查询通道。"
	bodyClean := "星海数据库项目组于周四发布 3.0 长期支持版本，核心引入向量化列式引擎与零拷贝查询通道。"
	if !FingerprintsNearDuplicate(nil, BuildTextFingerprint(bodyWithFM), nil, BuildTextFingerprint(bodyClean)) {
		t.Fatal("body with leading YAML frontmatter should match clean body after stripping")
	}
	plainHR := "---\nPlain prose quote without metadata\n---\nMore body."
	if StripLeadingFrontmatter(plainHR) != plainHR {
		t.Fatalf("plain markdown horizontal rule should not be stripped, got %q", StripLeadingFrontmatter(plainHR))
	}
	unclosedMultiline := "---\ntitle: Hello --- World\nbody without closing delimiter"
	if _, ok := ExtractFrontmatterTitle(unclosedMultiline); ok {
		t.Fatal("multiline text without standalone closing --- line must not match inline ---")
	}

	// 6. Summary/Snippet 窄口剥离 .shtml.md 单行 frontmatter（含前导 BOM），严防单行散文误剥与 HTML 二次反转义
	wscnSummary := "\ufeff--- title: 星海数据库 3.0 周四发布! source: 社区资讯 datetime: 2026-11-19T09:42:05+08:00 importance: 0 canonical_url: https://news.example.com/doc.shtml --- 来源:开源周刊 正文开始。"
	if got := CleanResultSummary(wscnSummary); got != "来源:开源周刊 正文开始。" {
		t.Fatalf("expected inline YAML frontmatter stripped from summary, got %q", got)
	}
	if got := CleanResultSnippet(wscnSummary); got != "来源:开源周刊 正文开始。" {
		t.Fatalf("expected inline YAML frontmatter stripped from snippet, got %q", got)
	}
	for _, prose := range []string{
		"--- Reminder: check the source: docs --- Next paragraph",
		"--- source: NewsWire --- Benchmarks improved 5% today.",
		"--- title: Only frontmatter without trailing body ---",
	} {
		if got := CleanResultSummary(prose); got != prose {
			t.Fatalf("non-frontmatter or bodyless text %q should stay intact, got %q", prose, got)
		}
	}
	if !IsCleanResultTitle("--- Go 1.26: What's New ---") {
		t.Fatal("decorative title with colon must not be flagged as YAML frontmatter")
	}
	if got := CleanResultTitle("&amp;lt;b&amp;gt;Title&amp;lt;/b&amp;gt;"); got != "&lt;b&gt;Title&lt;/b&gt;" {
		t.Fatalf("CleanResultTitle must unescape HTML entities at most once, got %q", got)
	}
}

func TestCJKTradToSimpFingerprintFolding(t *testing.T) {
	// 1. 校验编译期繁简折叠表严格升序、范围合法、无自映射且全局满足单步不动点（fold(fold(r)) == fold(r)）
	var prev uint16
	for i, entry := range cjkTradToSimpTable {
		trad := uint16(entry >> 16)
		simp := rune(entry & 0xFFFF)
		if trad < 0x3400 || trad > 0x9FFF || simp < 0x3400 || simp > 0x9FFF || simp == rune(trad) {
			t.Fatalf("entry[%d] invalid pair 0x%04X -> 0x%04X", i, trad, simp)
		}
		if i > 0 && trad <= prev {
			t.Fatalf("cjkTradToSimpTable not strictly ascending at index %d: 0x%04X <= 0x%04X", i, trad, prev)
		}
		prev = trad
		if got := foldCJKForFingerprint(rune(trad)); got != simp {
			t.Fatalf("foldCJKForFingerprint(0x%04X) = 0x%04X, want 0x%04X", trad, got, simp)
		}
		if again := foldCJKForFingerprint(simp); again != simp {
			t.Fatalf("non-idempotent fold: 0x%04X -> 0x%04X -> 0x%04X", trad, simp, again)
		}
	}
	for _, untouched := range []rune{-1, 'A', 'あ', 0x33FF, 0xA000, 0x20000} {
		if got := foldCJKForFingerprint(untouched); got != untouched {
			t.Fatalf("out-of-range rune 0x%X must remain unchanged, got 0x%X", untouched, got)
		}
	}
	if !slices.Equal(
		NormalizeTitleForDedup("开源网络协议栈发布新内核 优化并发吞吐 - 科技日報", "科技日报"),
		NormalizeTitleForDedup("開源網絡協議棧發布新內核 優化並發吞吐", "科技日報"),
	) {
		t.Fatal("expected Traditional/Simplified site suffix to strip consistently")
	}

	// 2. 简繁同稿镜像（简体版 vs 繁体版）必须精准识别为近重复
	stTitleSimp := NormalizeTitleForDedup("开源网络协议栈发布新内核 支持零拷贝转发 实测延迟显著降低", "科技日報")
	stBodySimp := BuildTextFingerprint("开源网络基金会近日正式发布新一代协议栈内核，全面重构数据平面与异步调度模块，呼吁生态组件尽快完成接口适配以获得更高吞吐。维护团队还透露，新内核已完成跨区域大规模压力测试，在复杂网络环境下依然保持稳定响应。与此同时，开发文档与迁移指南已同步上线社区官网供查阅。")
	stTitleTrad := NormalizeTitleForDedup("開源網絡協議棧發布新內核 支持零拷貝轉發 實測延遲顯著降低", "科技日報")
	stBodyTrad := BuildTextFingerprint("開源網絡基金會近日正式發布新一代協議棧內核，全面重構數據平面與異步調度模塊，呼籲生態組件盡快完成接口適配以獲得更高吞吐。維護團隊還透露，新內核已完成跨區域大規模壓力測試，在複雜網絡環境下依然保持穩定響應。與此同時，開發文檔與遷移指南已同步上線社區官網供查閱。")
	if !slices.Equal(stTitleSimp, stTitleTrad) {
		t.Fatalf("expected Simplified/Traditional mirrored headlines to fold identically: simp=%v trad=%v", stTitleSimp, stTitleTrad)
	}
	if !FingerprintsNearDuplicate(stTitleSimp, stBodySimp, stTitleTrad, stBodyTrad) {
		t.Fatal("expected Simplified and Traditional mirror copies of the same article to match")
	}

	// 3. 繁体快讯 vs 简体转载同稿匹配，而不同报道（即便同主题含繁简）绝不误合并
	cnTitleTrad := NormalizeTitleForDedup("星海數據庫開源引擎完成跨雲基準測試 吞吐提升三倍", "開源資訊網")
	cnBodyTrad := BuildTextFingerprint("技術快訊11月11日電 據社區評測報告消息，開源分布式數據庫星海引擎在最新跨雲基準測試中將查詢吞吐量提升至每秒百萬級別，單節點內存開銷較上一版本降低約四成。")
	cnTitleSimp := NormalizeTitleForDedup("星海数据库开源引擎完成跨云基准测试 吞吐提升三倍", "开发订阅")
	cnBodySimp := BuildTextFingerprint("技术快讯11月11日电 据社区评测报告消息，开源分布式数据库星海引擎在最新跨云基准测试中将查询吞吐量提升至每秒百万级别，单节点内存开销较上一版本降低约四成。")
	if !FingerprintsNearDuplicate(cnTitleTrad, cnBodyTrad, cnTitleSimp, cnBodySimp) {
		t.Fatal("expected Traditional and Simplified syndicated reprints to match")
	}

	otherTitle := NormalizeTitleForDedup("星海數據庫社區公佈年度路線圖 計畫新增向量檢索與冷熱分層", "雲端週報")
	otherBody := BuildTextFingerprint("星海數據庫維護委員會發佈年度規劃，確認未來兩個季度將重點補齊向量索引與對象存儲冷熱分層功能，並擴大自動化回歸測試集群規模，截至目前已收錄超過五千條邊界測試用例。")
	if FingerprintsNearDuplicate(cnTitleSimp, cnBodySimp, otherTitle, otherBody) {
		t.Fatal("distinct Traditional article on same topic must NOT be collapsed")
	}
}
