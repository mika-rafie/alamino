package fakegh

import (
	"strconv"
	"strings"
)

// pageSize is how many files or checks GitHub gives per page of a query.
const pageSize = 100

// api answers gh api graphql for the two queries the code under test sends:
// a pull request with its files, and the checks of a commit. It tells them
// apart by what they ask for, since it parses no GraphQL.
func (s *session) api() int {
	if len(s.call.words) != 2 || s.call.words[1] != "graphql" {
		return s.fail("fake gh: api answers graphql only: %v", s.call.words)
	}
	if host := s.call.values["hostname"]; host != s.forge.Host {
		return s.fail("fake gh: api without --hostname %s would ask the host gh guesses", s.forge.Host)
	}
	f := s.call.fields
	if f["owner"]+"/"+f["name"] != s.forge.Repo {
		return s.fail("GraphQL: Could not resolve to a Repository with the name '%s/%s'. (repository)", f["owner"], f["name"])
	}
	start := 0
	if cursor, ok := f["cursor"]; ok {
		n, err := strconv.Atoi(cursor)
		if err != nil {
			return s.fail("fake gh: cursor %q is not one the fake gave", cursor)
		}
		start = n
	}
	query := f["query"]
	switch {
	case strings.Contains(query, "pullRequest(number:"):
		return s.pullRequest(start)
	case strings.Contains(query, "statusCheckRollup"):
		return s.rollup(start)
	}
	return s.fail("fake gh: query not answered: %s", query)
}

func page(total, start int) (end int, info map[string]any) {
	end = min(start+pageSize, total)
	var cursor any
	if end > start {
		cursor = strconv.Itoa(end)
	}
	return end, map[string]any{"hasNextPage": end < total, "endCursor": cursor}
}

func (s *session) pullRequest(start int) int {
	n, err := strconv.Atoi(s.call.fields["number"])
	if err != nil {
		return s.fail("fake gh: %q is not a pull request number", s.call.fields["number"])
	}
	pr := s.forge.PR(n)
	if pr == nil {
		return s.fail("GraphQL: Could not resolve to a PullRequest with the number of %d. (repository.pullRequest)", n)
	}
	end, info := page(len(pr.Files), start)
	nodes := []map[string]any{}
	for _, path := range pr.Files[min(start, end):end] {
		nodes = append(nodes, map[string]any{"path": path})
	}
	var mergeCommit any
	if pr.MergeCommit != "" {
		mergeCommit = map[string]any{"oid": pr.MergeCommit}
	}
	mergeable, mergeState := pr.Mergeable, pr.MergeState
	if mergeable == "" {
		mergeable = "MERGEABLE"
	}
	if mergeState == "" {
		mergeState = "CLEAN"
	}
	return s.json(map[string]any{"data": map[string]any{"repository": map[string]any{"pullRequest": map[string]any{
		"number":            pr.Number,
		"url":               s.forge.URL(pr.Number),
		"state":             pr.State,
		"isCrossRepository": pr.CrossRepository,
		"title":             pr.Title,
		"body":              pr.Body,
		"baseRefName":       pr.Base,
		"headRefName":       pr.Head,
		"headRefOid":        pr.HeadCommit,
		"mergeable":         mergeable,
		"mergeStateStatus":  mergeState,
		"mergeCommit":       mergeCommit,
		"changedFiles":      len(pr.Files),
		"files":             map[string]any{"nodes": nodes, "pageInfo": info},
	}}}})
}

func (s *session) known(commit string) bool {
	if _, ok := s.forge.Checks[commit]; ok {
		return true
	}
	if _, ok := s.forge.Runs[commit]; ok {
		return true
	}
	for _, head := range s.forge.Branches {
		if head == commit {
			return true
		}
	}
	for _, pr := range s.forge.PRs {
		if pr.HeadCommit == commit || pr.MergeCommit == commit {
			return true
		}
	}
	return false
}

func (s *session) rollup(start int) int {
	commit := s.call.fields["oid"]
	if !s.known(commit) {
		return s.json(map[string]any{"data": map[string]any{"repository": map[string]any{"object": nil}}})
	}
	checks := s.forge.Checks[commit]
	if len(checks) == 0 {
		return s.json(map[string]any{"data": map[string]any{"repository": map[string]any{"object": map[string]any{"statusCheckRollup": nil}}}})
	}
	end, info := page(len(checks), start)
	nodes := []map[string]any{}
	for i, check := range checks[min(start, end):end] {
		if check.Status {
			nodes = append(nodes, map[string]any{
				"__typename": "StatusContext", "id": "SC_" + strconv.Itoa(start+i+1),
				"context": check.Name, "state": check.State, "targetUrl": check.Link,
			})
			continue
		}
		var app any
		if check.App != "" {
			app = map[string]any{"slug": check.App, "databaseId": 15368}
		}
		nodes = append(nodes, map[string]any{
			"__typename": "CheckRun", "databaseId": start + i + 1, "name": check.Name,
			"status": check.RunStatus, "conclusion": nullable(check.Conclusion),
			"startedAt": nullable(check.StartedAt), "completedAt": nullable(check.CompletedAt),
			"detailsUrl": check.Link, "checkSuite": map[string]any{"app": app},
		})
	}
	return s.json(map[string]any{"data": map[string]any{"repository": map[string]any{"object": map[string]any{
		"statusCheckRollup": map[string]any{"contexts": map[string]any{"nodes": nodes, "pageInfo": info}},
	}}}})
}

func nullable(text string) any {
	if text == "" {
		return nil
	}
	return text
}
