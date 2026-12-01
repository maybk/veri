package router

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"veri/internal/core"
	"veri/internal/spec"
	"veri/internal/urlnorm"
)

func TestFusionContentFingerprintDedupAndAntiDoubleCounting(t *testing.T) {
	t1 := time.Date(2026, 11, 19, 16, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 20, 5, 40, 0, 0, time.UTC)
	auth75, auth80 := 0.75, 0.80

	syndicatedCopy1 := `# 星海数据库 3.0 正式发布，带来全新列式引擎
2026-11-20 13:36:24 来源：开源观察
开源观察讯 11月20日，星海数据库社区正式发布 3.0 长期支持版本，核心引入向量化列式执行引擎与零拷贝查询通道。基准测试数据显示，在十亿级日志表聚合场景下，新版本的平均查询耗时降低约 62%，内存占用下降近一半。社区维护团队披露的架构说明显示，本次迭代同步重构了多副本一致性协议，支持毫秒级故障切换与跨可用区自动负载均衡。`

	syndicatedCopy2 := `# 星海数据库 3.0 正式发布，带来全新列式引擎
开源观察 8小时前 35评论
11月20日，星海数据库社区正式发布 3.0 长期支持版本，核心引入向量化列式执行引擎与零拷贝查询通道。基准测试数据显示，在十亿级日志表聚合场景下，新版本的平均查询耗时降低约 62%，内存占用下降近一半。社区维护团队披露的架构说明显示，本次迭代同步重构了多副本一致性协议，支持毫秒级故障切换与跨可用区自动负载均衡。`

	syndicatedCopy3 := `问AI · 零拷贝查询通道如何降低分布式集群内存占用? 开源观察讯 11月20日,星海数据库社区正式发布 3.0 长期支持版本,核心引入向量化列式执行引擎与零拷贝查询通道。基准测试数据显示,在十亿级日志表聚合场景下,新版本的平均查询耗时降低约 62%,内存占用下降近一半。社区维护团队披露的架构说明显示,本次迭代同步重构了多副本一致性协议,支持毫秒级故障切换与跨可用区自动负载均衡。`

	independentReport := `星海数据库项目组于本周四公开 3.0 发行说明，重点聚焦于混合事务分析处理负载的稳定性改进。与此前版本相比，存储层采用分段压缩索引并移除了全局元数据锁瓶颈。维护者在升级指南中提醒，旧版自定义插件需按新接口重新编译，集群滚动升级前建议先在预发环境完成回放校验。`

	ds := &fakeSearcher{
		name: spec.ProviderDeepSeek,
		caps: core.Capabilities{MaxCount: 20},
		outcome: &core.SearchOutcome{
			Results: []core.Result{
				// 同分支返回 2 篇同一通稿（http 镜像站 + https wap 移动端壳）
				{
					Rank: 1, Title: "星海数据库 3.0 正式发布，带来全新列式引擎",
					URL: "http://mirror-a.example/tech/20261120/c1001.shtml", Site: "技术快报",
					Published: &t1, Summary: syndicatedCopy1, Authority: &auth75,
				},
				{
					Rank: 2, Title: "星海数据库 3.0 正式发布，带来全新列式引擎",
					URL: "https://wap.mirror-b.example/a/202611201001.html", Site: "移动资讯",
					Published: &t1, Summary: syndicatedCopy2,
				},
				{
					Rank: 3, Title: "开源容器运行时新版本深度解读",
					URL: "https://example.cn/runtime-v4", Site: "系统周刊",
					Summary: "开源容器运行时新版本大幅优化冷启动镜像挂载路径，支持按需分页加载与隔离沙箱快照，适合大规模无服务器工作负载部署。",
				},
			},
		},
	}

	wsa := &fakeSearcher{
		name: spec.ProviderTencentWSA,
		caps: core.Capabilities{MaxCount: 20},
		outcome: &core.SearchOutcome{
			Results: []core.Result{
				// 独立报道（标题高度相似但正文完全独立）不应被误合并
				{
					Rank: 1, Title: "性能纪录刷新 星海数据库 3.0 正式发布，带来全新列式引擎",
					URL: "https://news.example.com/tech/2026-11-20/doc-1.shtml", Site: "系统工程报",
					Summary: independentReport,
				},
				// 跨源命中同一通稿（https 桌面端 + 更高 authority 0.80 -> 应胜出作为代表 URL，且合并为 deepseek+tencent_wsa 共识）
				{
					Rank: 2, Title: "星海数据库 3.0 正式发布，带来全新列式引擎",
					URL: "https://news.example.org/rain/a/20261120A001", Site: "云端周刊",
					Published: &t2, Summary: syndicatedCopy3, Authority: &auth80,
				},
			},
		},
	}

	r := New(Options{
		SearchProviders: []string{spec.ProviderDeepSeek, spec.ProviderTencentWSA},
		FusionProviders: []string{spec.ProviderDeepSeek, spec.ProviderTencentWSA},
		FusionK:         60,
	}, []core.Provider{ds, wsa})

	env, err := r.Search(context.Background(), &core.SearchRequest{
		Query:    "星海数据库 3.0 列式引擎 发布",
		Count:    5,
		Strategy: core.StrategyFusion,
	})
	if err != nil || !env.OK {
		t.Fatalf("fusion search failed: env=%+v err=%v", env, err)
	}
	if len(env.Results) != 3 {
		t.Fatalf("expected 3 unique results after collapsing 3 syndicated copies into 1, got %d: %+v", len(env.Results), env.Results)
	}

	top := env.Results[0]
	if top.URL != "https://news.example.org/rain/a/20261120A001" {
		t.Fatalf("expected HTTPS desktop high-authority representative URL, got %s", top.URL)
	}
	if !slices.Equal(top.Providers, []string{spec.ProviderDeepSeek, spec.ProviderTencentWSA}) {
		t.Fatalf("expected deduplicated cross-engine consensus providers [deepseek tencent_wsa], got %v", top.Providers)
	}
	if top.Published == nil || !top.Published.Equal(t1) {
		t.Fatalf("expected earliest published timestamp %v preserved, got %v", t1, top.Published)
	}
	if !strings.Contains(strings.Join(env.Meta.Notes, "; "), "deduped 2 near-duplicate results by content fingerprint") {
		t.Fatalf("expected transparent dedup note, got %v", env.Meta.Notes)
	}

	// 验证簇内代表页择优与字段合并后，URL 绑定元数据（Site/Icon）绝不跨站错配，但同 URL 可正常回填
	resolved := resolveClusterResult([]clusterMember{
		{result: core.Result{URL: "http://mirror.example/1", Title: "Story", Site: "OldMirror", Icon: "http://mirror.example/fav.ico"}, urlKey: urlnorm.Key("http://mirror.example/1"), branchID: 0, rank: 1},
		{result: core.Result{URL: "https://origin.example/1", Title: "Story", Site: "", Icon: ""}, urlKey: urlnorm.Key("https://origin.example/1"), branchID: 1, rank: 1},
		{result: core.Result{URL: "https://zaker.example/2", Title: "Story", Site: "MirrorFeed", Icon: "https://zaker.example/fav.ico"}, urlKey: urlnorm.Key("https://zaker.example/2"), branchID: 2, rank: 2},
	}, []string{"a", "b", "c"}, false)
	if resolved.URL != "https://origin.example/1" || resolved.Site != "" || resolved.Icon != "" {
		t.Fatalf("cross-host cluster members must not inject foreign Site/Icon onto winning representative, got %+v", resolved)
	}
	sameHost := core.Result{URL: "https://origin.example/1", Title: "Story", Site: "OriginSite", Icon: "https://origin.example/fav.ico"}
	mergeResultMetadata(&resolved, sameHost, true)
	if resolved.Site != "OriginSite" || resolved.Icon != "https://origin.example/fav.ico" {
		t.Fatalf("same-URL merge should still backfill missing Site/Icon, got %+v", resolved)
	}

	// 验证同分支防双计分：单个分支内 3 条同稿转载（Rank 1,2,3）的 RRF 分数必须严格等于单次 Rank 1，不得超越跨源双命中条目
	spamBranch := &fakeSearcher{
		name: "spammer",
		caps: core.Capabilities{MaxCount: 20},
		outcome: &core.SearchOutcome{
			Results: []core.Result{
				{Rank: 1, Title: "星海数据库 3.0 正式发布，带来全新列式引擎", URL: "https://a.example/1", Summary: syndicatedCopy1},
				{Rank: 2, Title: "星海数据库 3.0 正式发布，带来全新列式引擎", URL: "https://b.example/2", Summary: syndicatedCopy2},
				{Rank: 3, Title: "星海数据库 3.0 正式发布，带来全新列式引擎", URL: "https://c.example/3", Summary: syndicatedCopy3},
				{Rank: 4, Title: "Official Release Spec", URL: "https://docs.example.org/spec-v3", Summary: "Official release specification detailing storage layout and protocol compatibility."},
			},
		},
	}
	cleanBranch := &fakeSearcher{
		name: "clean",
		caps: core.Capabilities{MaxCount: 20},
		outcome: &core.SearchOutcome{
			Results: []core.Result{
				{Rank: 2, Title: "Official Release Spec", URL: "https://docs.example.org/spec-v3", Summary: "Official release specification detailing storage layout and protocol compatibility."},
			},
		},
	}
	rGuard := New(Options{
		FusionProviders: []string{"spammer", "clean"},
		FusionK:         60,
	}, []core.Provider{spamBranch, cleanBranch})
	guardEnv, err := rGuard.Search(context.Background(), &core.SearchRequest{
		Query:    "星海数据库 3.0",
		Count:    5,
		Strategy: core.StrategyFusion,
	})
	if err != nil || len(guardEnv.Results) != 2 {
		t.Fatalf("anti-double-count fusion failed: env=%+v err=%v", guardEnv, err)
	}
	// docs.example.org 跨源双命中（1/64 + 1/62 > 1/61）必须排第一；若同分支未防双计分则 spammer 三副本会以 1/61+1/62+1/63 反超！
	if guardEnv.Results[0].URL != "https://docs.example.org/spec-v3" {
		t.Fatalf("same-branch syndications must not double-count RRF score; expected docs.example.org #1, got %+v", guardEnv.Results)
	}
	if !slices.Equal(guardEnv.Results[1].Providers, []string{"spammer"}) {
		t.Fatalf("same-branch reprints must not duplicate provider name in Providers[], got %v", guardEnv.Results[1].Providers)
	}
}

func TestAutoDedupPrefersCleanTitleAndSingleStaysRaw(t *testing.T) {
	body := `11月18日，开源编译器项目组发布了新一期季度性能基准报告。报告显示，新版本在增量构建场景下编译速度提升 42%，内存峰值下降 28%。按默认优化档位测试，二进制产物体积缩小 15%，跨平台交叉编译管线已全面投入生产验证。`
	auth := 1.0
	ds := &fakeSearcher{
		name: spec.ProviderDeepSeek,
		caps: core.Capabilities{MaxCount: 20},
		outcome: &core.SearchOutcome{
			Results: []core.Result{
				{
					Rank: 1, Title: "开源编译器，最新基准、架构演进→ - 开源编译器，最新基准、架构演进→",
					URL: "https://portal-a.example/dy/article/1001.html", Site: "移动资讯",
					Summary: body, Authority: &auth,
				},
				{
					Rank: 2, Title: "开源编译器，最新基准、架构演进",
					URL: "https://origin.example.com/article/detail/1001.html", Site: "开发日报",
					Summary: body, Authority: &auth,
				},
				{
					Rank: 3, Title: "开源编译器，最新基准、架构演进→ - 科技头条",
					URL: "https://portal-b.example/article/1001/", Site: "科技头条",
					Summary: body, Authority: &auth,
				},
			},
		},
	}

	r := New(Options{SearchProviders: []string{spec.ProviderDeepSeek}}, []core.Provider{ds})

	// 1. auto 默认链启用指纹去重，并优选无重复拼接脏标题的原发链接
	autoEnv, err := r.Search(context.Background(), &core.SearchRequest{Query: "开源编译器基准", Count: 5})
	if err != nil || !autoEnv.OK {
		t.Fatalf("auto search failed: %v", err)
	}
	if len(autoEnv.Results) != 1 || autoEnv.Results[0].URL != "https://origin.example.com/article/detail/1001.html" {
		t.Fatalf("expected auto dedup to keep clean origin.example.com original, got %+v", autoEnv.Results)
	}
	if !strings.Contains(strings.Join(autoEnv.Meta.Notes, "; "), "deduped 2 near-duplicate results") {
		t.Fatalf("expected auto dedup note, got %v", autoEnv.Meta.Notes)
	}

	// 2. 显式单源锁定 single（-p deepseek）保留上游原始条数，便于单源排错审计
	singleEnv, err := r.Search(context.Background(), &core.SearchRequest{
		Query:     "开源编译器基准",
		Count:     5,
		Providers: []string{spec.ProviderDeepSeek},
	})
	if err != nil || !singleEnv.OK || len(singleEnv.Results) != 3 {
		t.Fatalf("expected single locked search to stay raw with 3 results, got len=%d err=%v", len(singleEnv.Results), err)
	}

	// 3. 融合模式下同 URL 命中：干净标题可修复前序重复拼接脏标题，且高排名的脏标题不得覆盖已有的干净标题
	dirtyHi := &fakeSearcher{
		name: "dirty",
		caps: core.Capabilities{MaxCount: 20},
		outcome: &core.SearchOutcome{
			Results: []core.Result{
				{Rank: 1, Title: "开源编译器最新基准发布 - 开源编译器最新基准发布", URL: "https://example.org/bench", Summary: "Summary A"},
			},
		},
	}
	cleanLo := &fakeSearcher{
		name: "clean",
		caps: core.Capabilities{MaxCount: 20},
		outcome: &core.SearchOutcome{
			Results: []core.Result{
				{Rank: 1, Title: "其他结果", URL: "https://example.org/other", Summary: "Other"},
				{Rank: 2, Title: "开源编译器最新基准发布", URL: "https://example.org/bench", Summary: "Summary B"},
			},
		},
	}
	rRepair := New(Options{FusionProviders: []string{"dirty", "clean"}, FusionK: 60}, []core.Provider{dirtyHi, cleanLo})
	repEnv, err := rRepair.Search(context.Background(), &core.SearchRequest{Query: "compiler bench", Count: 5, Strategy: core.StrategyFusion})
	if err != nil || len(repEnv.Results) != 2 || repEnv.Results[0].Title != "开源编译器最新基准发布" {
		t.Fatalf("expected clean title to repair duplicated title on same URL, got %+v err=%v", repEnv.Results, err)
	}
	rKeep := New(Options{FusionProviders: []string{"clean", "dirty"}, FusionK: 60}, []core.Provider{cleanLo, dirtyHi})
	keepEnv, err := rKeep.Search(context.Background(), &core.SearchRequest{Query: "compiler bench", Count: 5, Strategy: core.StrategyFusion})
	if err != nil || len(keepEnv.Results) != 2 || keepEnv.Results[0].Title != "开源编译器最新基准发布" {
		t.Fatalf("expected better-ranked dirty title not to overwrite clean title on same URL, got %+v err=%v", keepEnv.Results, err)
	}
}

func TestCanonicalSelectionHygieneConsensusAndOrderIndependence(t *testing.T) {
	body := `星海数据库项目组于本周四公开 3.0 长期支持版本，核心引入向量化列式执行引擎与零拷贝查询通道。基准测试数据显示，十亿级日志表聚合平均耗时降低约 62%，内存占用下降近一半。社区维护团队披露的路线图显示，下一阶段将重点完善多租户隔离与冷热分层归档能力。`
	auth75, auth80 := 0.75, 0.80
	cleanURL := "https://news.example.com/tech/2026-11-20/doc-1001.shtml"
	mdMirrorURL := cleanURL + ".md"
	dirtyFMTitle := "---title: 性能纪录刷新 星海数据库 3.0 正式发布source: 技术快讯datetime: 2026-11-20T18:26:1408:00canonical_url: " + cleanURL + "--- " + body

	// 1. 两家引擎返回干净 .shtml，第三家返回 .shtml.md（含脏 frontmatter 标题且 authority=0.80 > 0.75）
	//    无论分支顺序如何，干净正式 .shtml 页面必须稳定胜出！
	mkTriple := func(order []string) *core.Envelope {
		ds := &fakeSearcher{
			name: spec.ProviderDeepSeek,
			caps: core.Capabilities{MaxCount: 10},
			outcome: &core.SearchOutcome{Results: []core.Result{
				{Rank: 1, Title: "性能纪录刷新 星海数据库 3.0 正式发布", URL: cleanURL, Site: "系统工程报", Summary: body, Authority: &auth75},
			}},
		}
		kn := &fakeSearcher{
			name: spec.ProviderKeenable,
			caps: core.Capabilities{MaxCount: 10},
			outcome: &core.SearchOutcome{Results: []core.Result{
				{Rank: 1, Title: "性能纪录刷新 星海数据库 3.0 正式发布", URL: cleanURL, Summary: body},
			}},
		}
		wsa := &fakeSearcher{
			name: spec.ProviderTencentWSA,
			caps: core.Capabilities{MaxCount: 10},
			outcome: &core.SearchOutcome{Results: []core.Result{
				{Rank: 1, Title: dirtyFMTitle, URL: mdMirrorURL, Site: "系统工程报", Summary: body, Authority: &auth80},
			}},
		}
		r := New(Options{FusionProviders: order, FusionK: 60}, []core.Provider{ds, kn, wsa})
		env, err := r.Search(context.Background(), &core.SearchRequest{Query: "星海数据库 3.0", Count: 5, Strategy: core.StrategyFusion})
		if err != nil || !env.OK {
			t.Fatalf("fusion order %v failed: %v", order, err)
		}
		return env
	}

	for _, order := range [][]string{
		{spec.ProviderDeepSeek, spec.ProviderKeenable, spec.ProviderTencentWSA},
		{spec.ProviderTencentWSA, spec.ProviderKeenable, spec.ProviderDeepSeek},
	} {
		env := mkTriple(order)
		if len(env.Results) != 1 || env.Results[0].URL != cleanURL || env.Results[0].Title != "性能纪录刷新 星海数据库 3.0 正式发布" {
			t.Fatalf("order %v: expected clean .shtml representative, got %+v", order, env.Results)
		}
	}

	// 2. 即使 1v1 且 .shtml.md 标题已干净、authority 更高，派生镜像后缀也不得覆盖正式 HTML 原页
	res1v1 := resolveClusterResult([]clusterMember{
		{result: core.Result{Title: "性能纪录刷新", URL: mdMirrorURL, Authority: &auth80}, urlKey: urlnorm.Key(mdMirrorURL), branchID: 0, rank: 1},
		{result: core.Result{Title: "性能纪录刷新", URL: cleanURL, Authority: &auth75}, urlKey: urlnorm.Key(cleanURL), branchID: 1, rank: 2},
	}, []string{"wsa", "ds"}, false)
	if res1v1.URL != cleanURL {
		t.Fatalf("expected HTML canonical URL over .shtml.md mirror, got %s", res1v1.URL)
	}

	// 3. 跨引擎 URL 共识（2 票 > 1 票）与顺序无关，且不跨异构引擎盲比未校准 Authority
	urlConsensus := "https://consensus.example.com/a/20261120.html"
	urlSingle := "https://reprint.example.com/a/20261120.html"
	for _, members := range [][]clusterMember{
		{
			{result: core.Result{Title: "Headline", URL: urlSingle, Authority: &auth80}, urlKey: urlnorm.Key(urlSingle), branchID: 0, rank: 1},
			{result: core.Result{Title: "Headline", URL: urlConsensus, Authority: &auth75}, urlKey: urlnorm.Key(urlConsensus), branchID: 1, rank: 2},
			{result: core.Result{Title: "Headline", URL: urlConsensus}, urlKey: urlnorm.Key(urlConsensus), branchID: 2, rank: 3},
		},
		{
			{result: core.Result{Title: "Headline", URL: urlConsensus}, urlKey: urlnorm.Key(urlConsensus), branchID: 2, rank: 3},
			{result: core.Result{Title: "Headline", URL: urlConsensus, Authority: &auth75}, urlKey: urlnorm.Key(urlConsensus), branchID: 1, rank: 2},
			{result: core.Result{Title: "Headline", URL: urlSingle, Authority: &auth80}, urlKey: urlnorm.Key(urlSingle), branchID: 0, rank: 1},
		},
	} {
		got := resolveClusterResult(members, []string{"a", "b", "c"}, false)
		if got.URL != urlConsensus {
			t.Fatalf("expected 2-vote canonical URL %s independent of order, got %s", urlConsensus, got.URL)
		}
	}

	// 4. 同簇存在无 .md 孪生网页时优先网页版；独立原生 Markdown（如 GitHub README.md）不受任何惩罚
	twinRes := resolveClusterResult([]clusterMember{
		{result: core.Result{Title: "API Guide", URL: "https://docs.example.com/guide.md"}, urlKey: urlnorm.Key("https://docs.example.com/guide.md"), branchID: 0, rank: 1},
		{result: core.Result{Title: "API Guide", URL: "https://docs.example.com/guide"}, urlKey: urlnorm.Key("https://docs.example.com/guide"), branchID: 1, rank: 2},
	}, []string{"a", "b"}, false)
	if twinRes.URL != "https://docs.example.com/guide" {
		t.Fatalf("expected HTML twin /guide over /guide.md, got %s", twinRes.URL)
	}
	ghURL := "https://github.com/org/repo/blob/main/README.md"
	ghMember := clusterMember{result: core.Result{Title: "README.md", URL: ghURL}, urlKey: urlnorm.Key(ghURL)}
	if canonicalHygieneScore(ghMember, map[string]struct{}{ghMember.urlKey: {}}) != 12 {
		t.Fatalf("standalone GitHub README.md must not be penalized as derived mirror")
	}

	// 5. 同引擎 auto 去重仍可参考同尺度的校准 Authority，且无 frontmatter 的超长正文脏标题被卫生门禁淘汰
	auth50, auth90 := 0.50, 0.90
	singleAuth := resolveClusterResult([]clusterMember{
		{result: core.Result{Title: "Headline", URL: "https://low.example/1", Authority: &auth50}, urlKey: urlnorm.Key("https://low.example/1"), branchID: 0, rank: 1},
		{result: core.Result{Title: "Headline", URL: "https://high.example/1", Authority: &auth90}, urlKey: urlnorm.Key("https://high.example/1"), branchID: 0, rank: 2},
	}, nil, true)
	if singleAuth.URL != "https://high.example/1" {
		t.Fatalf("same-engine auto dedup should honor calibrated authority, got %s", singleAuth.URL)
	}
	overlongTitle := strings.Repeat("正文误入标题段落内容", 30)
	dumpGuard := resolveClusterResult([]clusterMember{
		{result: core.Result{Title: overlongTitle, URL: "https://dump.example/1"}, urlKey: urlnorm.Key("https://dump.example/1"), branchID: 0, rank: 1},
		{result: core.Result{Title: "Clean Headline", URL: "https://clean.example/1"}, urlKey: urlnorm.Key("https://clean.example/1"), branchID: 1, rank: 2},
	}, []string{"a", "b"}, false)
	if dumpGuard.URL != "https://clean.example/1" {
		t.Fatalf("overlong body-dumped title should lose to clean headline, got %+v", dumpGuard)
	}

	// 6. 转载页摘要夹带 180 字 YAML frontmatter 经单源清洗后，不再凭空“注水”覆盖原发站更长的干净摘要，且不泄露异站 canonical_url
	origBody := "开源分布式数据库星海引擎完成 3.0 大版本发布，以全新向量化列式引擎与零拷贝管道为核心升级，查询性能远超此前所有稳定版，标志着社区架构演进正式从单机存储延伸至跨区域弹性分析平台。维护团队还同步发布了滚动升级校验工具与完整兼容矩阵，可显著降低集群切换风险。"
	reprintShorterBody := "开源分布式数据库星海引擎完成 3.0 大版本发布，以全新向量化列式引擎与零拷贝管道为核心升级，查询性能远超此前所有稳定版，标志着社区架构演进正式从单机存储延伸至跨区域弹性分析平台。"
	paddedSummary := "--- title: 星海数据库 3.0 周四发布 source: 社区资讯 datetime: 2026-11-19T09:42:05+08:00 importance: 0 canonical_url: https://news.example.com/roll/2026-11-19/doc-1002.shtml --- " + reprintShorterBody
	originClean, _ := core.SanitizeResults(spec.ProviderKeenable, []core.Result{
		{Title: "星海数据库 3.0 周四发布 - 开源周刊", URL: "https://weekly.example.org/articles/3786", Summary: origBody},
	}, core.DetailSummary, false, urlnorm.Key)
	mirrorPadded, _ := core.SanitizeResults(spec.ProviderTencentWSA, []core.Result{
		{Title: "星海数据库 3.0 周四发布", URL: "https://news.example.com/roll/2026-11-19/doc-1002.shtml.md", Summary: paddedSummary},
	}, core.DetailSummary, false, urlnorm.Key)
	rNoPad := New(Options{FusionProviders: []string{spec.ProviderKeenable, spec.ProviderTencentWSA}, FusionK: 60}, []core.Provider{
		&fakeSearcher{name: spec.ProviderKeenable, caps: core.Capabilities{MaxCount: 10}, outcome: &core.SearchOutcome{Results: originClean}},
		&fakeSearcher{name: spec.ProviderTencentWSA, caps: core.Capabilities{MaxCount: 10}, outcome: &core.SearchOutcome{Results: mirrorPadded}},
	})
	noPadEnv, err := rNoPad.Search(context.Background(), &core.SearchRequest{Query: "星海数据库 3.0", Count: 5, Strategy: core.StrategyFusion})
	if err != nil || len(noPadEnv.Results) != 1 {
		t.Fatalf("expected 1 merged result, got env=%+v err=%v", noPadEnv, err)
	}
	if noPadEnv.Results[0].URL != "https://weekly.example.org/articles/3786" || strings.Contains(noPadEnv.Results[0].Summary, "canonical_url") || noPadEnv.Results[0].Summary != origBody {
		t.Fatalf("frontmatter-padded reprint must not leak canonical_url or overwrite longer clean original summary, got %+v", noPadEnv.Results[0])
	}

	// 7. 单源 auto 模式下简繁同稿镜像（简体版 + 繁体版）自动去重，且对外展示标题/摘要原样保留不改写字形
	stSimpTitle := "开源网络协议栈发布新内核 支持零拷贝转发 实测延迟显著降低"
	stSimpBody := "开源网络基金会近日正式发布新一代协议栈内核，全面重构数据平面与异步调度模块，呼吁生态组件尽快完成接口适配以获得更高吞吐。维护团队还透露，新内核已完成跨区域大规模压力测试，在复杂网络环境下依然保持稳定响应。与此同时，开发文档与迁移指南已同步上线社区官网供查阅。"
	stTradTitle := "開源網絡協議棧發布新內核 支持零拷貝轉發 實測延遲顯著降低"
	stTradBody := "開源網絡基金會近日正式發布新一代協議棧內核，全面重構數據平面與異步調度模塊，呼籲生態組件盡快完成接口適配以獲得更高吞吐。維護團隊還透露，新內核已完成跨區域大規模壓力測試，在複雜網絡環境下依然保持穩定響應。與此同時，開發文檔與遷移指南已同步上線社區官網供查閱。"
	stDS := &fakeSearcher{
		name: spec.ProviderDeepSeek,
		caps: core.Capabilities{MaxCount: 10},
		outcome: &core.SearchOutcome{Results: []core.Result{
			{Rank: 1, Title: stSimpTitle, URL: "https://portal.example.com/zh-hans/loadnext/0/1001", Site: "科技日報", Summary: stSimpBody},
			{Rank: 2, Title: stTradTitle, URL: "https://portal.example.com/realtime/1001/article", Site: "科技日報", Summary: stTradBody},
		}},
	}
	rST := New(Options{SearchProviders: []string{spec.ProviderDeepSeek}}, []core.Provider{stDS})
	stEnv, err := rST.Search(context.Background(), &core.SearchRequest{Query: "开源网络协议栈 新内核", Count: 5})
	if err != nil || len(stEnv.Results) != 1 || stEnv.Results[0].Title != stSimpTitle {
		t.Fatalf("expected auto search to collapse Simplified/Traditional mirror while keeping original text, got env=%+v err=%v", stEnv, err)
	}
}

func TestMergeAuthorsPreservesOrderAndDeduplicatesCaseInsensitive(t *testing.T) {
	got := mergeAuthors([]string{"Alice", ""}, []string{"alice", "Bob"})
	if strings.Join(got, ",") != "Alice,Bob" {
		t.Fatalf("mergeAuthors got %v, want [Alice Bob]", got)
	}
}
