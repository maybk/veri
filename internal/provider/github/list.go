package github

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"veri/internal/core"
)

type listPageMeta struct {
	page             int
	nextPage         int
	lastPage         int
	totalCount       int
	hasTotal         bool
	filterLabel      string
	searchQuery      string
	ref              string
	allFilteredAsPRs bool
}

func (p *Provider) fetchIssueList(ctx context.Context, origURL string, rt parsedRoute) (*core.FetchOutcome, error) {
	lq, err := parseIssueListQuery(rt.rawQuery, rt.owner, rt.repo, false)
	if err != nil {
		return nil, err
	}
	if lq.useSearch {
		return p.fetchSearchedIssuesOrPRs(ctx, origURL, rt, lq, false)
	}

	params := url.Values{}
	params.Set("state", lq.state)
	params.Set("per_page", strconv.Itoa(defaultListItemsPerPage))
	params.Set("page", strconv.Itoa(lq.page))
	if len(lq.labels) > 0 {
		params.Set("labels", strings.Join(lq.labels, ","))
	}
	if lq.sort != "" {
		params.Set("sort", lq.sort)
	}
	if lq.direction != "" {
		params.Set("direction", lq.direction)
	}

	endpoint := fmt.Sprintf("%s/repos/%s/%s/issues?%s",
		p.apiBaseURL, url.PathEscape(rt.owner), url.PathEscape(rt.repo), params.Encode())
	res, err := p.doGitHubGET(ctx, p.apiClient, endpoint, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	var rawItems []issueWire
	if err := json.Unmarshal(res.body, &rawItems); err != nil {
		return nil, core.WrapError(core.CodeUpstreamBadResponse, "failed to decode GitHub issues list JSON", err).WithProvider(ProviderName)
	}

	items := make([]issueWire, 0, len(rawItems))
	for _, it := range rawItems {
		if it.PullRequest != nil {
			continue
		}
		items = append(items, it)
	}

	nextPage, lastPage := parseLinkPagination(res.linkHeader)
	meta := listPageMeta{
		page:             lq.page,
		nextPage:         nextPage,
		lastPage:         lastPage,
		filterLabel:      lq.filterLabel,
		allFilteredAsPRs: len(rawItems) > 0 && len(items) == 0,
	}
	return renderIssueListOutcome(origURL, rt, items, meta, res.reqID, res.noStore), nil
}

func (p *Provider) fetchPRList(ctx context.Context, origURL string, rt parsedRoute) (*core.FetchOutcome, error) {
	lq, err := parseIssueListQuery(rt.rawQuery, rt.owner, rt.repo, true)
	if err != nil {
		return nil, err
	}
	if lq.useSearch {
		return p.fetchSearchedIssuesOrPRs(ctx, origURL, rt, lq, true)
	}

	params := url.Values{}
	params.Set("state", lq.state)
	params.Set("per_page", strconv.Itoa(defaultListItemsPerPage))
	params.Set("page", strconv.Itoa(lq.page))
	if lq.sort != "" {
		params.Set("sort", lq.sort)
	}
	if lq.direction != "" {
		params.Set("direction", lq.direction)
	}

	endpoint := fmt.Sprintf("%s/repos/%s/%s/pulls?%s",
		p.apiBaseURL, url.PathEscape(rt.owner), url.PathEscape(rt.repo), params.Encode())
	res, err := p.doGitHubGET(ctx, p.apiClient, endpoint, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	var items []pullWire
	if err := json.Unmarshal(res.body, &items); err != nil {
		return nil, core.WrapError(core.CodeUpstreamBadResponse, "failed to decode GitHub pull requests list JSON", err).WithProvider(ProviderName)
	}

	nextPage, lastPage := parseLinkPagination(res.linkHeader)
	meta := listPageMeta{
		page:        lq.page,
		nextPage:    nextPage,
		lastPage:    lastPage,
		filterLabel: lq.filterLabel,
	}
	return renderPRListOutcome(origURL, rt, items, meta, res.reqID, res.noStore), nil
}

func (p *Provider) fetchSearchedIssuesOrPRs(ctx context.Context, origURL string, rt parsedRoute, lq issueListQuery, isPR bool) (*core.FetchOutcome, error) {
	params := url.Values{}
	params.Set("q", lq.searchQ)
	params.Set("per_page", strconv.Itoa(defaultListItemsPerPage))
	params.Set("page", strconv.Itoa(lq.page))
	if lq.sort != "" {
		params.Set("sort", lq.sort)
	}
	if lq.direction != "" {
		params.Set("order", lq.direction)
	}

	endpoint := fmt.Sprintf("%s/search/issues?%s", p.apiBaseURL, params.Encode())
	res, err := p.doGitHubGET(ctx, p.apiClient, endpoint, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	var sr searchIssuesWire
	if err := json.Unmarshal(res.body, &sr); err != nil {
		return nil, core.WrapError(core.CodeUpstreamBadResponse, "failed to decode GitHub search issues JSON", err).WithProvider(ProviderName)
	}

	nextPage, lastPage := parseLinkPagination(res.linkHeader)
	meta := listPageMeta{
		page:        lq.page,
		nextPage:    nextPage,
		lastPage:    lastPage,
		totalCount:  sr.TotalCount,
		hasTotal:    true,
		searchQuery: lq.displayQ,
	}
	if isPR {
		prs := make([]pullWire, 0, len(sr.Items))
		for _, it := range sr.Items {
			pr := pullWire{
				Number:    it.Number,
				Title:     it.Title,
				State:     it.State,
				Draft:     it.Draft,
				HTMLURL:   it.HTMLURL,
				CreatedAt: it.CreatedAt,
				UpdatedAt: it.UpdatedAt,
				User:      it.User,
				Labels:    it.Labels,
			}
			if it.PullRequest != nil {
				pr.MergedAt = it.PullRequest.MergedAt
			}
			prs = append(prs, pr)
		}
		return renderPRListOutcome(origURL, rt, prs, meta, res.reqID, res.noStore), nil
	}
	return renderIssueListOutcome(origURL, rt, sr.Items, meta, res.reqID, res.noStore), nil
}

func (p *Provider) fetchDiscussionList(ctx context.Context, origURL string, rt parsedRoute) (*core.FetchOutcome, error) {
	q, _ := url.ParseQuery(rt.rawQuery)
	page := parseListPage(q)

	params := url.Values{}
	params.Set("per_page", strconv.Itoa(defaultListItemsPerPage))
	params.Set("page", strconv.Itoa(page))

	endpoint := fmt.Sprintf("%s/repos/%s/%s/discussions?%s",
		p.apiBaseURL, url.PathEscape(rt.owner), url.PathEscape(rt.repo), params.Encode())
	res, err := p.doGitHubGET(ctx, p.apiClient, endpoint, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	var items []discussionWire
	if err := json.Unmarshal(res.body, &items); err != nil {
		return nil, core.WrapError(core.CodeUpstreamBadResponse, "failed to decode GitHub discussions list JSON", err).WithProvider(ProviderName)
	}

	nextPage, lastPage := parseLinkPagination(res.linkHeader)
	meta := listPageMeta{page: page, nextPage: nextPage, lastPage: lastPage}
	return renderDiscussionListOutcome(origURL, rt, items, meta, res.reqID, res.noStore), nil
}

func (p *Provider) fetchReleaseList(ctx context.Context, origURL string, rt parsedRoute) (*core.FetchOutcome, error) {
	q, _ := url.ParseQuery(rt.rawQuery)
	page := parseListPage(q)

	params := url.Values{}
	params.Set("per_page", strconv.Itoa(defaultReleasesPerPage))
	params.Set("page", strconv.Itoa(page))

	endpoint := fmt.Sprintf("%s/repos/%s/%s/releases?%s",
		p.apiBaseURL, url.PathEscape(rt.owner), url.PathEscape(rt.repo), params.Encode())
	res, err := p.doGitHubGET(ctx, p.apiClient, endpoint, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	var items []releaseWire
	if err := json.Unmarshal(res.body, &items); err != nil {
		return nil, core.WrapError(core.CodeUpstreamBadResponse, "failed to decode GitHub releases list JSON", err).WithProvider(ProviderName)
	}

	nextPage, lastPage := parseLinkPagination(res.linkHeader)
	meta := listPageMeta{page: page, nextPage: nextPage, lastPage: lastPage}
	return renderReleaseListOutcome(origURL, rt, items, meta, res.reqID, res.noStore), nil
}

func (p *Provider) fetchCommitList(ctx context.Context, origURL string, rt parsedRoute) (*core.FetchOutcome, error) {
	q, _ := url.ParseQuery(rt.rawQuery)
	page := parseListPage(q)

	params := url.Values{}
	params.Set("per_page", strconv.Itoa(defaultListItemsPerPage))
	params.Set("page", strconv.Itoa(page))
	if rt.ref != "" {
		params.Set("sha", rt.ref)
	}

	endpoint := fmt.Sprintf("%s/repos/%s/%s/commits?%s",
		p.apiBaseURL, url.PathEscape(rt.owner), url.PathEscape(rt.repo), params.Encode())
	res, err := p.doGitHubGET(ctx, p.apiClient, endpoint, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	var items []commitWire
	if err := json.Unmarshal(res.body, &items); err != nil {
		return nil, core.WrapError(core.CodeUpstreamBadResponse, "failed to decode GitHub commits list JSON", err).WithProvider(ProviderName)
	}

	nextPage, lastPage := parseLinkPagination(res.linkHeader)
	meta := listPageMeta{page: page, nextPage: nextPage, lastPage: lastPage, ref: rt.ref}
	return renderCommitListOutcome(origURL, rt, items, meta, res.reqID, res.noStore), nil
}
