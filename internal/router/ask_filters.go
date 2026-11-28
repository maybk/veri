package router

import (
	"fmt"
	"strings"
	"time"

	"veri/internal/core"
	"veri/internal/urlnorm"
)

type askFilterPlan struct {
	adapted           core.AskRequest
	degraded          []string
	unsupported       []string
	promptSites       []string
	promptExclude     []string
	promptFresh       *core.Freshness
	unverifiableFresh bool
}

// planAskFilters 按 Answerer 单次请求能力规划三档过滤（原生 / 提示约束 / 严格跳过）。
func planAskFilters(caps core.AnswerCaps, req *core.AskRequest, now time.Time) askFilterPlan {
	adapted := *req
	adapted.Filters = core.Filters{}
	plan := askFilterPlan{adapted: adapted}

	f := req.Filters
	nativeSitesUsed := false

	if len(f.Sites) > 0 {
		canNative := caps.Sites > 0 && len(f.Sites) <= caps.Sites && (caps.SitePaths || !urlnorm.HasPathDomainFilter(f.Sites))
		if canNative {
			plan.adapted.Filters.Sites = f.Sites
			nativeSitesUsed = true
		} else if req.StrictFilters {
			plan.unsupported = append(plan.unsupported, "unsupported:sites")
		} else {
			plan.promptSites = f.Sites
			plan.degraded = append(plan.degraded, "sites:prompt")
		}
	}

	if len(f.ExcludeSites) > 0 {
		blockedByMutex := nativeSitesUsed && caps.SiteExcludeMutuallyExclusive
		canNative := !blockedByMutex && caps.ExcludeSites > 0 && len(f.ExcludeSites) <= caps.ExcludeSites && (caps.SitePaths || !urlnorm.HasPathDomainFilter(f.ExcludeSites))
		if canNative {
			plan.adapted.Filters.ExcludeSites = f.ExcludeSites
		} else if req.StrictFilters {
			plan.unsupported = append(plan.unsupported, "unsupported:exclude_sites")
		} else {
			plan.promptExclude = f.ExcludeSites
			plan.degraded = append(plan.degraded, "exclude_sites:prompt")
		}
	}

	if f.Freshness != nil {
		canNative := supportsAskFreshness(caps.Freshness, f.Freshness)
		if canNative {
			plan.adapted.Filters.Freshness = f.Freshness
		} else if req.StrictFilters {
			plan.unsupported = append(plan.unsupported, "unsupported:freshness")
		} else {
			plan.promptFresh = f.Freshness
			plan.degraded = append(plan.degraded, "freshness:prompt")
			plan.unverifiableFresh = !caps.PublishedDates
		}
	}

	if len(plan.unsupported) == 0 && (len(plan.promptSites) > 0 || len(plan.promptExclude) > 0 || plan.promptFresh != nil) {
		block := buildAskConstraintBlock(plan.promptFresh, plan.promptSites, plan.promptExclude, now)
		if block != "" {
			plan.adapted.Question = strings.TrimSpace(req.Question) + "\n\n" + block
		}
	}
	if len(plan.unsupported) == 0 && caps.FilterHints && !req.StrictFilters {
		// 非 --strict 下声明 FilterHints 的适配器保留完整过滤条件，使其在提示约束与引用核查兜底的同时，
		// 仍可将各自渠道原生支持的过滤维（如 web 域名、x 日期）透传给上游。
		plan.adapted.Filters = req.Filters
	}
	return plan
}

func supportsAskFreshness(sup core.TimeSupport, f *core.Freshness) bool {
	if f == nil {
		return true
	}
	switch sup {
	case core.TimeBoth, core.TimeAbsolute:
		return true
	case core.TimeRelative:
		return f.IsRelative()
	case core.TimeAfterOnly:
		return !f.After.IsZero() && f.Before.IsZero()
	default:
		return false
	}
}

func buildAskConstraintBlock(fresh *core.Freshness, sites, excludeSites []string, now time.Time) string {
	var lines []string
	if fresh != nil {
		if clause := formatFreshnessConstraint(fresh, now); clause != "" {
			lines = append(lines, "- "+clause)
		}
	}
	if len(sites) > 0 {
		lines = append(lines, fmt.Sprintf("- Only rely on sources from these domains: %s.", strings.Join(sites, ", ")))
	}
	if len(excludeSites) > 0 {
		lines = append(lines, fmt.Sprintf("- Do not rely on sources from these domains: %s.", strings.Join(excludeSites, ", ")))
	}
	if len(lines) == 0 {
		return ""
	}
	lines = append(lines, "- If no sources satisfy these constraints, state that directly instead of citing out-of-scope sources.")
	return "[Search constraints from the user]\n" + strings.Join(lines, "\n")
}

func formatFreshnessConstraint(f *core.Freshness, now time.Time) string {
	const dateLayout = "2006-01-02"
	hasAfter := !f.After.IsZero()
	hasBefore := !f.Before.IsZero()

	switch {
	case hasAfter && hasBefore:
		return fmt.Sprintf("Only rely on sources published between %s and %s (UTC).", f.After.UTC().Format(dateLayout), f.Before.UTC().Format(dateLayout))
	case hasAfter && f.IsRelative():
		ref := f.ReferenceTime(now).UTC().Format(dateLayout)
		return fmt.Sprintf("Only rely on sources published between %s and %s (UTC).", f.After.UTC().Format(dateLayout), ref)
	case hasAfter:
		return fmt.Sprintf("Only rely on sources published on or after %s (UTC).", f.After.UTC().Format(dateLayout))
	case hasBefore:
		return fmt.Sprintf("Only rely on sources published on or before %s (UTC).", f.Before.UTC().Format(dateLayout))
	default:
		return ""
	}
}

// auditAskCitations 对走提示约束的回答引用执行域名与发布时间核查，越界项标记 out_of_scope（绝不删除）。
func auditAskCitations(plan askFilterPlan, citations []core.Citation) (notes []string) {
	if len(plan.degraded) == 0 {
		return nil
	}
	notes = append(notes, fmt.Sprintf("prompt constraints applied (not strict filtering): %s", strings.Join(plan.degraded, ", ")))
	if plan.unverifiableFresh {
		notes = append(notes, "freshness constraint applied via prompt; upstream does not return source publication dates to verify")
	}

	var citedViolations, consultedViolations int
	for i := range citations {
		c := &citations[i]
		violated := false
		if len(plan.promptSites) > 0 && !urlnorm.MatchesAnyDomain(c.URL, plan.promptSites) {
			violated = true
		}
		if !violated && len(plan.promptExclude) > 0 && urlnorm.MatchesAnyDomain(c.URL, plan.promptExclude) {
			violated = true
		}
		if !violated && plan.promptFresh != nil && c.Published != nil {
			if !withinFreshness(*c.Published, plan.promptFresh) {
				violated = true
			}
		}
		if violated {
			c.OutOfScope = true
			if c.Cited {
				citedViolations++
			} else {
				consultedViolations++
			}
		}
	}
	if citedViolations > 0 {
		notes = append(notes, fmt.Sprintf("%d cited source(s) fell outside prompt constraints (marked out_of_scope)", citedViolations))
	}
	if consultedViolations > 0 {
		notes = append(notes, fmt.Sprintf("%d consulted source(s) fell outside prompt constraints (marked out_of_scope)", consultedViolations))
	}
	return notes
}
