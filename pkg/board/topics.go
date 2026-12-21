// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"
	stderrors "errors"
	"regexp"
	"strings"
	"time"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"

	"github.com/google/uuid"

	"github.com/bborbe/vault-ui/pkg/activity"
	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/session"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// topicSectionHeading is the heading whose bullets carry a topic's tracked work.
const topicSectionHeading = "## Goals"

// bulletWikilinkRe is the leading wikilink of a bullet, alias stripped.
var bulletWikilinkRe = regexp.MustCompile(`^\[\[([^\]|]+)(?:\|[^\]]*)?\]\]`)

// TopicNotFoundError reports a topic id the vault cannot resolve.
type TopicNotFoundError struct {
	TopicID string
}

func (e TopicNotFoundError) Error() string {
	return "Topic not found: " + e.TopicID
}

// ListTopics reproduces GET /api/topics.
func (b *board) ListTopics(ctx context.Context, query TopicQuery) ([]api.TopicResponse, error) {
	all, err := b.vaults.Vaults(ctx)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "list vaults")
	}
	selected := b.selectVaults(all, query.Vaults)

	now := b.clock.Now().UTC().Time()
	cutoff := now.Add(time.Duration(query.UpcomingHours) * time.Hour)

	registryIDs := b.signals.RegistrySessionIDs(ctx)
	seenIDs := b.signals.SeenSessionIDs(ctx)
	seenLocalIDs := b.signals.SeenLocalSessionIDs(ctx)
	seenLocations := b.signals.SeenLocations(ctx)
	liveIDsUnknown := !b.signals.LiveIDsKnown()
	resumeIDs := b.signals.ResumeSessionIDs(ctx)

	responses := make([]api.TopicResponse, 0, len(selected))
	for _, vault := range selected {
		if vault.TopicsFolder == "" {
			continue
		}
		items, listErr := b.ops.List(vault).Execute(
			ctx, vault.Path, vault.Name, vault.TopicsFolder, nil, true, "", "",
		)
		if listErr != nil {
			return nil, errors.Wrapf(ctx, listErr, "list topics for vault %s", vault.Name)
		}
		b.registerRowSessionIDs(ctx, "topics:"+vault.VaultName, openRowSessionIDs(items))

		// One transcript memo per vault: the item loop classifies each row, and
		// rows can share a session, so the memo keeps the vault to one lookup per
		// distinct session instead of one per row per field.
		transcripts := &transcriptMemo{
			probe:    b.transcriptProbe(),
			evidence: b.evidenceProbe(),
			values:   map[string]*libtime.DateTime{},
		}

		params := session.ClassifyParams{
			Now:                 b.clock.Now().UTC(),
			LiveWindow:          session.DefaultLiveWindow,
			ResumeSessionIDs:    resumeIDs,
			RegistrySessionIDs:  registryIDs,
			SeenSessionIDs:      seenIDs,
			SeenLocalSessionIDs: seenLocalIDs,
			SeenLocations:       seenLocations,
			LiveIDsUnknown:      liveIDsUnknown,
		}

		// One ListPages for the whole vault, exactly as the task path reads its
		// page-derived fields: the topic's `jira:` value is not on the list item.
		pageFieldsByTopic := b.topicPageFieldsByTopic(vault)

		// One task-status read for the whole vault: blocker resolution consults it
		// per row, so building it inside the loop would scan the cached task list
		// once per topic. The map is keyed by vault name, so it is read per vault,
		// not hoisted above the vault loop.
		statuses := b.taskStatuses(vault.VaultName)

		for _, item := range items {
			// The same Done window as tasks and goals, on the topic's
			// `completed:` date (carried as CompletedDate). An undated completed
			// topic is hidden.
			if item.Status == "completed" && !completedInWindow(item.CompletedDate, now) {
				continue
			}
			visible, upcoming, deferred, deferErr := deferVisibility(
				ctx, item.DeferDate, now, cutoff,
			)
			if deferErr != nil {
				return nil, deferErr
			}
			if !visible {
				continue
			}
			blockers := b.uncompletedBlockers(statuses, item.BlockedBy)
			// Select one probe per row exactly as deriveTaskRow does: a finished or
			// unbound topic classifies from the in-memory live sets alone and costs
			// no wrapper call.
			var probe activity.TranscriptMtimeGetter = transcripts.TranscriptMtime
			if finishedStatuses[item.Status] || item.ClaudeSessionID == "" {
				probe = noTranscriptProbe
			}
			params.TranscriptMtime = probe
			params.Evidence = nil
			if !finishedStatuses[item.Status] && uuid.Validate(item.ClaudeSessionID) == nil {
				if ev, ok := transcripts.SessionEvidence(ctx, item.ClaudeSessionID); ok {
					params.Evidence = &ev
				}
			}
			state, reason := classifySessionID(ctx, item.ClaudeSessionID, params)
			var location *string
			if state == session.SessionStateLive {
				location = liveLocationPtr(state, b.signals.RegistryLocation(ctx, item.ClaudeSessionID))
			}
			response := api.TopicResponse{
				ID:                   item.Name,
				Title:                item.Name,
				Status:               item.Status,
				Phase:                strPtr(item.Phase),
				SessionState:         sessionStatePtr(state),
				SessionReason:        sessionReasonPtr(reason),
				Location:             location,
				ClaudeSessionID:      strPtr(item.ClaudeSessionID),
				ClaudeSessionStarted: pageFieldsByTopic[item.Name].started,
				Flag:                 item.Flag,
				Vault:                vault.Name,
				ObsidianURL:          topicURL(vault, item.Name),
				Assignee:             strPtr(item.Assignee),
				Priority:             priorityValue(item.Priority),
				DeferDate:            strPtr(item.DeferDate),
				CompletedDate:        strPtr(item.CompletedDate),
				ActivityDate: dateTimeString(activity.ComputeActivityDateWith(
					ctx,
					probe,
					parseDateTime(item.ModifiedDate),
					item.ClaudeSessionID,
				)),
				Jira:       pageFieldsByTopic[item.Name].jira,
				Mode:       pageFieldsByTopic[item.Name].mode,
				Running:    pageFieldsByTopic[item.Name].running,
				RunningSet: pageFieldsByTopic[item.Name].runningSet,
				Blockers:   blockers,
				Blocked:    len(blockers) > 0,
				Upcoming:   upcoming,
				Deferred:   deferred,
				HoldReason: b.holdFor(vault, holdKindTopic, item.Name),
			}
			if response.Flag {
				response.FlaggedState = b.flaggedStateFor(
					vault, holdKindTopic, item.Name, item.ClaudeSessionID,
				)
			}
			responses = append(responses, response)
		}
	}

	b.attachTopicJumpPanes(ctx, responses)
	b.attachTopicSessionTypes(ctx, responses)

	if query.SessionLive {
		live := make([]api.TopicResponse, 0, len(responses))
		for _, response := range responses {
			if response.SessionState != nil && *response.SessionState == string(session.SessionStateLive) {
				live = append(live, response)
			}
		}
		responses = live
	}
	return responses, nil
}

// attachTopicJumpPanes resolves the panes of the live topic rows in one batch and
// stamps each live row's JumpPane, mirroring attachGoalJumpPanes. A nil Panes
// dependency leaves every row's JumpPane nil, which is the feature-inert
// configuration. Only live rows are resolved: a headless manager is live but has
// no terminal.
func (b *board) attachTopicJumpPanes(ctx context.Context, responses []api.TopicResponse) {
	if b.panes == nil {
		return
	}
	seen := make(map[string]bool, len(responses))
	sessionIDs := make([]string, 0, len(responses))
	for i := range responses {
		sessionID := topicSessionID(responses[i])
		if !topicRowLive(responses[i]) || sessionID == "" || seen[sessionID] {
			continue
		}
		seen[sessionID] = true
		sessionIDs = append(sessionIDs, sessionID)
	}
	if len(sessionIDs) == 0 {
		return
	}
	panes := b.panes.ResolveAll(ctx, sessionIDs)
	for i := range responses {
		if !topicRowLive(responses[i]) {
			continue
		}
		if paneID, ok := panes[topicSessionID(responses[i])]; ok {
			value := paneID
			responses[i].JumpPane = &value
		}
	}
}

// attachTopicSessionTypes stamps each live topic's session type, mirroring
// attachSessionTypes on the task path.
func (b *board) attachTopicSessionTypes(ctx context.Context, responses []api.TopicResponse) {
	sessionIDs := make([]string, 0, len(responses))
	for i := range responses {
		if topicRowLive(responses[i]) {
			sessionIDs = append(sessionIDs, topicSessionID(responses[i]))
		}
	}
	types := b.resolveSessionTypes(ctx, sessionIDs)
	for i := range responses {
		if topicRowLive(responses[i]) {
			responses[i].SessionType = strPtr(types[topicSessionID(responses[i])])
		}
	}
}

// topicRowLive reports whether the response's classified session state is live.
func topicRowLive(response api.TopicResponse) bool {
	return response.SessionState != nil && *response.SessionState == string(session.SessionStateLive)
}

// topicSessionID returns the response's claude session id, or "" when absent.
func topicSessionID(response api.TopicResponse) string {
	if response.ClaudeSessionID == nil {
		return ""
	}
	return *response.ClaudeSessionID
}

// pageKeyFields is the per-page state the topic and goal boards derive from a page
// that their list rows do not carry: the page's `jira:` and `mode:` frontmatter
// values. The goal board reads only `mode` — a goal payload carries no jira key.
// Named pageKeyFields, not pageFields: tasks.go declares a local `pageFields`
// variable, and a package-scope type of that name would shadow it.
type pageKeyFields struct {
	jira       *string
	mode       *string
	started    *string
	running    bool
	runningSet bool
}

// topicPageFieldsByTopic returns each topic's `jira:` and `mode:` values from the
// vault-api source, keyed by the page name. The vault-api topic item carries both.
// No topic page declares `jira:` today, so it reads nil everywhere — the slot is
// wired so that a topic which starts tracking an issue renders its badge with no
// further code change.
func (b *board) topicPageFieldsByTopic(vault Vault) map[string]pageKeyFields {
	byName := map[string]pageKeyFields{}
	if b.source == nil {
		return byName
	}
	for _, t := range b.source.Topics(vault.VaultName) {
		byName[t.Title] = pageKeyFields{
			mode:       stringPtrOrNil(t.Mode),
			jira:       t.Jira,
			running:    t.Running,
			runningSet: t.RunningSet,
		}
	}
	return byName
}

// ShowTopic reproduces GET /api/topics/{topic_id}. The page body comes from
// vault-api's page read and the goal/task name sets from its list rows, so the
// topic-detail path opens no vault file of its own.
func (b *board) ShowTopic(
	ctx context.Context,
	vaultName, topicID string,
) (api.TopicDetailResponse, error) {
	all, err := b.vaults.Vaults(ctx)
	if err != nil {
		return api.TopicDetailResponse{}, errors.Wrap(ctx, err, "list vaults")
	}
	vault, ok := b.findVault(all, vaultName)
	if !ok {
		return api.TopicDetailResponse{}, UnknownVaultError{Vault: vaultName}
	}

	client := b.sourceClient()
	if client == nil {
		return api.TopicDetailResponse{}, errors.Wrapf(
			ctx, stderrors.New("no vault-api client"), "show topic %s", topicID,
		)
	}

	page, err := client.Page(ctx, vault.VaultName, topicPagePath(vault, topicID))
	if err != nil {
		var notFound vaultapi.NotFoundError
		if stderrors.As(err, &notFound) {
			return api.TopicDetailResponse{}, TopicNotFoundError{TopicID: topicID}
		}
		return api.TopicDetailResponse{}, errors.Wrapf(ctx, err, "show topic %s", topicID)
	}

	goalNames := b.sourceGoalNames(vault.VaultName)
	taskNames := b.sourceTaskNames(vault.VaultName)

	goals, tasks, unresolved := classifyTopicEntries(page.Content, goalNames, taskNames)

	status := b.topicStatus(vault.VaultName, topicID)
	if status == "" {
		status = "unknown"
	}

	return api.TopicDetailResponse{
		ID:          topicID,
		Title:       topicID,
		Status:      status,
		Vault:       vault.Name,
		ObsidianURL: topicURL(vault, topicID),
		Goals:       goals,
		Tasks:       tasks,
		Unresolved:  unresolved,
	}, nil
}

// sourceClient is the board's vault-api client, or nil when the board was built
// without a source (the test seam).
func (b *board) sourceClient() vaultapi.Client {
	if b.source == nil {
		return nil
	}
	return b.source.Client()
}

// topicPagePath is a topic page's vault-relative path.
func topicPagePath(vault Vault, topicID string) string {
	if vault.TopicsFolder != "" {
		return vault.TopicsFolder + "/" + topicID + ".md"
	}
	return topicID + ".md"
}

// topicStatus reads a topic row's status from the vault-api source, or "" when
// the source carries no such topic.
func (b *board) topicStatus(vaultName, topicID string) string {
	if b.source == nil {
		return ""
	}
	for _, topic := range b.source.Topics(vaultName) {
		if topic.Title == topicID || topic.ID == topicID {
			return topic.Status
		}
	}
	return ""
}

// sourceGoalNames is the set of goal page names vault-api reports for the vault.
func (b *board) sourceGoalNames(vaultName string) map[string]bool {
	names := map[string]bool{}
	if b.source == nil {
		return names
	}
	for _, goal := range b.source.Goals(vaultName) {
		names[goal.Title] = true
	}
	return names
}

// sourceTaskNames is the set of task page names vault-api reports for the vault.
func (b *board) sourceTaskNames(vaultName string) map[string]bool {
	names := map[string]bool{}
	if b.source == nil {
		return names
	}
	for _, task := range b.source.Tasks(vaultName) {
		names[task.Title] = true
	}
	return names
}

// topicURL builds the Obsidian deep link for a topic page.
func topicURL(vault Vault, topicID string) string {
	filePath := topicID + ".md"
	if vault.TopicsFolder != "" {
		filePath = vault.TopicsFolder + "/" + topicID + ".md"
	}
	return obsidianURL(vault.VaultName, filePath)
}

// parseTopicEntries returns the entry names of a topic page's `## Goals`
// section, mirroring Python `_parse_topic_entries`.
func parseTopicEntries(content string) []string {
	entries := []string{}
	inSection := false
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "## ") {
			if inSection {
				break
			}
			inSection = strings.TrimSpace(line) == topicSectionHeading
			continue
		}
		if !inSection || !strings.HasPrefix(line, "- ") {
			continue
		}
		match := bulletWikilinkRe.FindStringSubmatch(strings.TrimSpace(line[2:]))
		if match != nil {
			entries = append(entries, strings.TrimSpace(match[1]))
		}
	}
	return entries
}

// classifyTopicEntries splits a topic's entries into (goals, tasks, unresolved).
func classifyTopicEntries(
	content string,
	goalNames, taskNames map[string]bool,
) ([]string, []string, []string) {
	goals := []string{}
	tasks := []string{}
	unresolved := []string{}
	for _, name := range parseTopicEntries(content) {
		switch {
		case goalNames[name]:
			goals = append(goals, name)
		case taskNames[name]:
			tasks = append(tasks, name)
		default:
			unresolved = append(unresolved, name)
		}
	}
	return goals, tasks, unresolved
}
