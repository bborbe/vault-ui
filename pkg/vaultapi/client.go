// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package vaultapi is the HTTP client for the local vault-api service — the
// single page parser vault-ui reads from once its own index is removed. It
// reads the typed list endpoints only; it holds no index, parses no page and
// spawns no process.
package vaultapi

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bborbe/errors"
)

// DefaultBaseURL is the local vault-api origin when VAULT_API_URL is unset.
const DefaultBaseURL = "http://127.0.0.1:9091"

// requestTimeout bounds one list read. The board serves last-known rows on a
// timeout, so this is the ceiling before the unavailable state is entered.
const requestTimeout = 5 * time.Second

// writeTimeout bounds one mutating request. A write has no last-known-value
// fallback: abandoning it at the read deadline loses the operator's click,
// while a read that times out only shows a slightly older list. So the write
// path gets its own, longer ceiling and its own client — one shared
// http.Client imposes the read deadline on every write.
const writeTimeout = 20 * time.Second

// writeTimeoutEnv overrides writeTimeout on a scratch instance. It exists so a
// fault-injection run can make an apply overshoot deterministically instead of
// waiting for a loaded machine to produce the same effect by accident.
const writeTimeoutEnv = "VAULT_UI_WRITE_TIMEOUT"

// writeFaultDelayEnv arms a one-shot delay before the first mutating request of
// the process. Paired with a short writeTimeoutEnv it makes exactly one apply
// overshoot and the retry succeed, which is the only way to exercise the retry
// path on demand — a load-based trigger fires only sometimes and cannot be
// asserted. The delay is covered by the write deadline, which `write` derives
// from writeDeadline at the top of the call, so it really does overshoot; a
// client Timeout alone would bound only the request and let the sleep pass
// unmeasured.
const writeFaultDelayEnv = "VAULT_UI_WRITE_FAULT_DELAY"

// faultDelayArmed is true until the first mutating request has consumed the
// delay, so the hook affects one apply and never the whole run.
var faultDelayArmed atomic.Bool

func init() {
	faultDelayArmed.Store(true)
}

// writeDeadline is the write client's ceiling, overridable for fault injection.
func writeDeadline() time.Duration {
	raw := os.Getenv(writeTimeoutEnv)
	if raw == "" {
		return writeTimeout
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil || parsed <= 0 {
		return writeTimeout
	}
	return parsed
}

// takeFaultDelay returns the one-shot delay and consumes it. It returns zero
// for every call after the first, and zero when the variable is unset or
// unparseable, so a production process never sleeps here.
func takeFaultDelay() time.Duration {
	if !faultDelayArmed.CompareAndSwap(true, false) {
		return 0
	}
	parsed, err := time.ParseDuration(os.Getenv(writeFaultDelayEnv))
	if err != nil || parsed <= 0 {
		return 0
	}
	return parsed
}

// Config is the client's base URL and the shared gateway credential.
type Config struct {
	BaseURL string
	// GatewaySecret is sent as X-Gateway-Secret on every call. It is optional:
	// a vault-api running without GATEWAY_SECRET serves /api/v1/* unauthenticated,
	// and an empty value here sends no header, so a deployment without the
	// secret behaves exactly as it did before.
	GatewaySecret string
}

// GatewaySecretHeader is the header vault-api reads its shared secret from.
const GatewaySecretHeader = "X-Gateway-Secret"

// ConfigFromEnv reads VAULT_API_URL (defaulting to DefaultBaseURL) and
// GATEWAY_SECRET (empty = no auth).
func ConfigFromEnv() Config {
	base := os.Getenv("VAULT_API_URL")
	if base == "" {
		base = DefaultBaseURL
	}
	return Config{BaseURL: base, GatewaySecret: os.Getenv("GATEWAY_SECRET")}
}

// Client reads vault-api's list and page endpoints.
type Client interface {
	// BaseURL is the origin this client reads from, for the startup log line.
	BaseURL() string
	// ListTaskEnvelope reads GET /api/v1/tasks with the given query and returns
	// the whole envelope, including the coverage set vault-api reports in
	// `vaults`. The poll passes a status union so it downloads only the rows the
	// board shows; ListTasks drops the envelope.
	ListTaskEnvelope(ctx context.Context, query url.Values) (taskList, error)
	ListTasks(ctx context.Context, query url.Values) ([]Task, error)
	// ListAssignees reads GET /api/v1/assignees, narrowed to the given vaults.
	// The index it reads includes completed and aborted rows, which the filtered
	// task poll does not hold, so this is the assignee dropdown's source.
	ListAssignees(ctx context.Context, vaults []string) (AssigneeList, error)
	ListGoals(ctx context.Context) ([]Goal, error)
	ListTopics(ctx context.Context) ([]Topic, error)
	// Page reads one page's body together with the link and embed maps the
	// renderer needs. vaultName is the vault-cli name; empty selects the
	// service's primary vault.
	Page(ctx context.Context, vaultName string, pagePath string) (*Page, error)
	// Document reads one entity's typed content document — the frontmatter map
	// vault-api already parsed and the markdown body — from the content endpoint
	// its kind names.
	Document(
		ctx context.Context,
		vaultName string,
		kind DocumentKind,
		id string,
	) (*EntityDocument, error)
	// Backlinks reads the pages that link to pagePath.
	Backlinks(ctx context.Context, vaultName string, pagePath string) ([]Backlink, error)
	// Folders reads GET /api/v1/folders: the vault's Themes/Objectives/Goals/
	// Tasks directories. vaultName is the vault-cli name; empty selects the
	// service's primary vault.
	Folders(ctx context.Context, vaultName string) (Folders, error)
}

// ReadinessClient reads vault-api's GET /readiness verdict. It is deliberately
// separate from Client: the board's list reads need nothing from readiness, and
// the many list-only fakes in tests should not have to answer it. A Source whose
// client does not implement it simply has no per-vault readiness signal.
type ReadinessClient interface {
	// Readiness reads GET /readiness. A 200 carries the full verdict; a 503
	// (vault-api not ready) comes back as a StatusError, which the caller treats
	// as "no fresh verdict" rather than as an empty unavailable set.
	Readiness(ctx context.Context) (Readiness, error)
}

// Page is one vault-api page read: its body plus the resolver inputs the
// renderer needs. Links maps a wikilink target to the target's vault-relative
// path; Embeds maps an embedded page name to its body.
type Page struct {
	Vault   string            `json:"vault"`
	Path    string            `json:"path"`
	Name    string            `json:"name"`
	Content string            `json:"content"`
	Links   map[string]string `json:"links"`
	Embeds  map[string]string `json:"embeds"`
}

// Backlink is one page that links to the requested page.
type Backlink struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// NotFoundError reports that vault-api answered 404: the page or vault does not
// exist. It is returned as a value so callers can classify it with
// stderrors.As and map it to their own not-found response.
type NotFoundError struct{ Message string }

// Error implements error.
func (e NotFoundError) Error() string { return e.Message }

// StatusError reports a non-200, non-404 response. It is returned as a value so
// a caller can tell a 4xx rejection (an endpoint refusing a parameter) from a
// timeout or 5xx by classifying it with stderrors.As.
type StatusError struct {
	Code int
	// Starting is set when the response is vault-api's boot answer, a 503
	// carrying {"status":"starting"}.
	Starting bool
}

// Error implements error.
func (e StatusError) Error() string { return "status " + strconv.Itoa(e.Code) }

// Readiness is vault-api's GET /readiness verdict. Only the fields the board
// consumes are declared; the rest of the body is ignored.
//
// UnavailableVaults names every attached vault vault-api cannot index — a denied
// scan, say. Such a vault serves no rows, and a list query for it answers
// exactly as an empty vault does, so this is the only signal that tells the two
// apart. It is empty outside vault-api's multi-vault mode, and it never gates
// Ready: an attached vault's failure does not make vault-api unready.
//
// IndexingVaults names every attached vault whose first build is still running.
// Its rows are missing too, but nothing failed and the gap closes by itself. A
// server that predates the field reports such a vault as unavailable.
type Readiness struct {
	Ready             bool     `json:"ready"`
	Vault             string   `json:"vault"`
	UnavailableVaults []string `json:"unavailable_vaults"`
	IndexingVaults    []string `json:"indexing_vaults"`
}

// AssigneeList is the GET /api/v1/assignees envelope: the distinct assignee
// names across the selected vaults plus whether any task is unassigned.
type AssigneeList struct {
	Named         []string `json:"named"`
	HasUnassigned bool     `json:"has_unassigned"`
}

// backlinkList is the GET /api/v1/pages/{path}/backlinks envelope.
type backlinkList struct {
	Backlinks []Backlink `json:"backlinks"`
}

// Task is one vault-api task item. It carries the full field set the board
// renders: the frontmatter-derived fields (priority, due/planned/defer dates,
// blocked_by, jira, mode, claude_session_id) and the Open Questions section.
type Task struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Path            string   `json:"path"`
	Status          string   `json:"status"`
	Phase           string   `json:"phase"`
	TaskType        string   `json:"task_type"`
	Stage           string   `json:"stage"`
	Assignee        string   `json:"assignee"`
	Goals           []string `json:"goals"`
	Cluster         *string  `json:"cluster"`
	Flag            bool     `json:"flag"`
	Vault           string   `json:"vault"`
	UpdatedAt       string   `json:"updated_at"`
	BlockedBy       []string `json:"blocked_by"`
	ClaudeSessionID *string  `json:"claude_session_id"`
	// ClaudeSessionHost is the machine or cluster that created
	// ClaudeSessionID; nil means unknown.
	ClaudeSessionHost *string `json:"claude_session_host"`
	DueDate           *string `json:"due_date"`
	PlannedDate       *string `json:"planned_date"`
	DeferDate         *string `json:"defer_date"`
	// CompletedDate is the page's frontmatter completed_date as vault-api renders
	// it — YYYY-MM-DD or RFC3339, absent when the page carries none. Distinct from
	// UpdatedAt on purpose: UpdatedAt moves whenever a page is re-indexed, so it
	// cannot answer "when was this completed".
	CompletedDate *string        `json:"completed_date"`
	Priority      int            `json:"priority"`
	Jira          *string        `json:"jira"`
	Mode          *string        `json:"mode"`
	Role          *string        `json:"role"`
	OpenQuestions []OpenQuestion `json:"open_questions"`
	// Stopped and StopDate are the page's Stop mark (`stopped:` + `stop_date:`)
	// as vault-api serves it: Stopped is the raw truthy read, StopDate nil when
	// absent. FlagSetBy and FlagSetAt are the flag's provenance; together the four
	// decide whether a later operator re-flag has overridden the stop.
	Stopped   bool    `json:"stopped"`
	StopDate  *string `json:"stop_date"`
	FlagSetBy string  `json:"flag_set_by"`
	FlagSetAt *string `json:"flag_set_at"`
	// Running is the page's own `running:` frontmatter value — what the page
	// says should run — served by vault-api.
	Running bool `json:"running"`
	// RunningSet reports whether the page carries a `running` key at all,
	// served by vault-api, so an explicit false is told apart from an absent key.
	RunningSet bool `json:"running_set"`
}

// Goal is one vault-api goal item.
type Goal struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Path            string   `json:"path"`
	Status          string   `json:"status"`
	Phase           string   `json:"phase"`
	Themes          []string `json:"themes"`
	Assignee        string   `json:"assignee"`
	Priority        int      `json:"priority"`
	Vault           string   `json:"vault"`
	Flag            bool     `json:"flag"`
	ClaudeSessionID *string  `json:"claude_session_id"`
	// ClaudeSessionHost is the machine or cluster that created
	// ClaudeSessionID; nil means unknown.
	ClaudeSessionHost *string `json:"claude_session_host"`
	Role              string  `json:"role"`
	Mode              string  `json:"mode"`
	FlagSetBy         string  `json:"flag_set_by"`
	// DeferDate is the page's frontmatter defer_date, nil when it carries
	// none. The service emits the raw string, so an unquoted YAML date
	// arrives in Go's time.Time form rather than RFC3339.
	DeferDate *string `json:"defer_date"`
	// Completed is the page's frontmatter `completed:` — the date `vault-cli
	// goal complete` stamps — empty when absent. Goals and topics store their
	// finish date under this key, not the task key completed_date; the board's
	// Done window reads it.
	Completed string `json:"completed"`
	// Jira is the page's own `jira:` value, nil when it carries none. It is
	// what the goal card badges from; without it the card can only guess the
	// key from the title, so a goal whose filename does not lead with the key
	// shows no ticket at all.
	Jira *string `json:"jira"`
	// Stopped, StopDate and FlagSetAt carry the goal's Stop mark and flag time
	// on the same terms as Task's (FlagSetBy is above).
	Stopped   bool    `json:"stopped"`
	StopDate  *string `json:"stop_date"`
	FlagSetAt *string `json:"flag_set_at"`
	// Running is the page's own `running:` frontmatter value — what the page
	// says should run — served by vault-api.
	Running bool `json:"running"`
	// RunningSet reports whether the page carries a `running` key at all,
	// served by vault-api, so an explicit false is told apart from an absent key.
	RunningSet bool `json:"running_set"`
}

// Topic is one vault-api topic item.
type Topic struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Path            string   `json:"path"`
	Status          string   `json:"status"`
	Phase           string   `json:"phase"`
	Goals           []string `json:"goals"`
	Themes          []string `json:"themes"`
	Assignee        string   `json:"assignee"`
	Priority        int      `json:"priority"`
	Vault           string   `json:"vault"`
	Flag            bool     `json:"flag"`
	ClaudeSessionID *string  `json:"claude_session_id"`
	// ClaudeSessionHost is the machine or cluster that created
	// ClaudeSessionID; nil means unknown.
	ClaudeSessionHost *string `json:"claude_session_host"`
	Role              string  `json:"role"`
	Mode              string  `json:"mode"`
	FlagSetBy         string  `json:"flag_set_by"`
	// DeferDate is the page's frontmatter defer_date, nil when it carries
	// none, on the same terms as Goal.DeferDate.
	DeferDate *string `json:"defer_date"`
	// Completed is the page's `completed:`, on the same terms as Goal.Completed.
	Completed string `json:"completed"`
	// Jira is the page's own `jira:` value, on the same terms as Goal.Jira.
	// No topic page declares one today, so it reads nil everywhere — the field
	// is carried anyway, because the card's slot is wired to it.
	Jira *string `json:"jira"`
	// Running is the page's own `running:` frontmatter value — what the page
	// says should run — served by vault-api.
	Running bool `json:"running"`
	// RunningSet reports whether the page carries a `running` key at all,
	// served by vault-api, so an explicit false is told apart from an absent key.
	RunningSet bool `json:"running_set"`
}

// OpenQuestion is one item of a task's Open Questions section.
type OpenQuestion struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
}

// taskList is the GET /api/v1/tasks envelope.
//
// warnings is a COUNT, not a list: vault-api answers `"warnings": 112` for a
// vault with that many pages it could not parse. Declaring it []string made
// every live poll fail to decode ("cannot unmarshal number into Go struct
// field taskList.warnings"), so the board served no rows at all while the
// e2e stayed green — its stub never sent the field.
type taskList struct {
	Items           []Task `json:"items"`
	Total           int    `json:"total"`
	Warnings        int    `json:"warnings"`
	IndexAgeSeconds int    `json:"index_age_seconds"`
	// Vaults is the coverage set: the vaults vault-api served for this query.
	// The server's ListResponse[T] is one generic struct, so all three list
	// envelopes carry it. A list query cannot express coverage — a vault that
	// is not indexed and one whose rows are all filtered out both answer
	// items: []. Nil means the server predates the field; an empty slice means
	// it serves nothing.
	Vaults []string `json:"vaults"`
}

// goalList is the GET /api/v1/goals envelope.
type goalList struct {
	Items  []Goal   `json:"items"`
	Vaults []string `json:"vaults"`
}

// topicList is the GET /api/v1/topics envelope.
type topicList struct {
	Items  []Topic  `json:"items"`
	Vaults []string `json:"vaults"`
}

type client struct {
	baseURL       string
	gatewaySecret string
	http          *http.Client
	// httpWrite carries the longer write deadline. Reads keep http: a list read
	// falls back to the board's last-known rows, a write has nothing to fall
	// back to, so the two cannot share one ceiling.
	httpWrite *http.Client
}

// authorize adds the shared gateway credential when one is configured. Every
// call goes through it, so a vault-api running with GATEWAY_SECRET serves both
// reads and writes and a deployment without the secret sends no header at all.
func (c *client) authorize(req *http.Request) {
	if c.gatewaySecret != "" {
		req.Header.Set(GatewaySecretHeader, c.gatewaySecret)
	}
}

// New returns a Client reading from cfg.BaseURL. One shared http.Client carries
// the deadline for every call; no call builds its own. Its redirect policy
// refuses a target on a different host, so a redirect cannot carry the query to
// a host other than the configured vault-api origin.
func New(cfg Config) Client {
	return newClient(cfg)
}

// newClient builds the shared client the read and write surfaces both use, so
// the write endpoints inherit the same timeout and cross-host redirect refusal.
func newClient(cfg Config) *client {
	base, parseErr := url.Parse(cfg.BaseURL)
	refuseCrossHost := func(req *http.Request, _ []*http.Request) error {
		if parseErr != nil || base == nil || req.URL.Host != base.Host {
			return stderrors.New("refusing cross-host redirect to " + req.URL.String())
		}
		return nil
	}
	return &client{
		baseURL:       cfg.BaseURL,
		gatewaySecret: cfg.GatewaySecret,
		http: &http.Client{
			Timeout:       requestTimeout,
			CheckRedirect: refuseCrossHost,
		},
		httpWrite: &http.Client{
			Timeout:       writeDeadline(),
			CheckRedirect: refuseCrossHost,
		},
	}
}

// BaseURL is the configured origin.
func (c *client) BaseURL() string { return c.baseURL }

// ListTaskEnvelope reads GET /api/v1/tasks with the given query and returns the
// decoded envelope.
func (c *client) ListTaskEnvelope(ctx context.Context, query url.Values) (taskList, error) {
	var body taskList
	if err := c.get(ctx, "/api/v1/tasks?"+query.Encode(), &body); err != nil {
		return taskList{}, err
	}
	return body, nil
}

// ListTasks reads GET /api/v1/tasks with the given query.
func (c *client) ListTasks(ctx context.Context, query url.Values) ([]Task, error) {
	body, err := c.ListTaskEnvelope(ctx, query)
	if err != nil {
		return nil, err
	}
	return body.Items, nil
}

// ListAssignees reads GET /api/v1/assignees with one repeated `vault` parameter
// per name.
func (c *client) ListAssignees(ctx context.Context, vaults []string) (AssigneeList, error) {
	var body AssigneeList
	path := "/api/v1/assignees?" + url.Values{"vault": vaults}.Encode()
	if err := c.get(ctx, path, &body); err != nil {
		return AssigneeList{}, err
	}
	return body, nil
}

// ListGoals reads GET /api/v1/goals.
func (c *client) ListGoals(ctx context.Context) ([]Goal, error) {
	var body goalList
	if err := c.get(ctx, "/api/v1/goals", &body); err != nil {
		return nil, err
	}
	return body.Items, nil
}

// ListTopics reads GET /api/v1/topics.
func (c *client) ListTopics(ctx context.Context) ([]Topic, error) {
	var body topicList
	if err := c.get(ctx, "/api/v1/topics", &body); err != nil {
		return nil, err
	}
	return body.Items, nil
}

// Readiness reads GET /readiness: vault-api's readiness verdict, including the
// attached vaults whose index has not built. The read shares the list client's
// timeout, so a slow readiness answer is abandoned rather than held.
func (c *client) Readiness(ctx context.Context) (Readiness, error) {
	var body Readiness
	if err := c.get(ctx, "/readiness", &body); err != nil {
		return Readiness{}, err
	}
	return body, nil
}

// Page reads GET /api/v1/pages/{path}?vault={name}. The path is escaped per
// segment with the slashes preserved, matching pageview.PageURL's shape. A 404
// becomes a NotFoundError; every other failure is a plain error.
func (c *client) Page(ctx context.Context, vaultName string, pagePath string) (*Page, error) {
	var body Page
	if err := c.get(ctx, pageURL(pagePath, vaultName), &body); err != nil {
		return nil, err
	}
	return &body, nil
}

// Backlinks reads GET /api/v1/pages/{path}/backlinks?vault={name}.
func (c *client) Backlinks(
	ctx context.Context,
	vaultName string,
	pagePath string,
) ([]Backlink, error) {
	var body backlinkList
	if err := c.get(ctx, backlinksURL(pagePath, vaultName), &body); err != nil {
		return nil, err
	}
	return body.Backlinks, nil
}

// pageURL builds the page endpoint path with each segment escaped and the
// vault query parameter appended only when one is configured.
func pageURL(pagePath, vaultName string) string {
	return "/api/v1/pages/" + escapeSegments(pagePath) + vaultQuery(vaultName)
}

// backlinksURL builds the backlinks endpoint path.
func backlinksURL(pagePath, vaultName string) string {
	return "/api/v1/pages/" + escapeSegments(pagePath) + "/backlinks" + vaultQuery(vaultName)
}

// escapeSegments escapes a vault-relative path segment by segment so the
// slashes that separate folders survive.
func escapeSegments(pagePath string) string {
	segments := strings.Split(pagePath, "/")
	escaped := make([]string, len(segments))
	for i, segment := range segments {
		escaped[i] = url.PathEscape(segment)
	}
	return strings.Join(escaped, "/")
}

// vaultQuery renders ?vault=name, or nothing when the name is empty (the
// service then uses its primary vault).
func vaultQuery(vaultName string) string {
	if vaultName == "" {
		return ""
	}
	return "?vault=" + url.QueryEscape(vaultName)
}

// get performs one GET and decodes the JSON body into out.
func (c *client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return errors.Wrapf(ctx, err, "build request %s", path)
	}
	c.authorize(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.Wrapf(ctx, err, "get %s", path)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return NotFoundError{Message: "get " + path + ": not found"}
	}
	if resp.StatusCode != http.StatusOK {
		return StatusError{Code: resp.StatusCode, Starting: isStartingBody(resp)}
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return errors.Wrapf(ctx, err, "decode %s", path)
	}
	return nil
}

// isStartingBody reports whether a 503 carries vault-api's boot answer,
// {"status":"starting"}: the process is up and still building its first index.
func isStartingBody(resp *http.Response) bool {
	if resp.StatusCode != http.StatusServiceUnavailable {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return false
	}
	return isStartingBodyBytes(body)
}

// isStartingBodyBytes reports whether body is vault-api's boot answer,
// {"status":"starting"}. The status-code gate lives in the callers, so a caller
// that has already drained the body can share the check without re-reading it.
func isStartingBodyBytes(body []byte) bool {
	var parsed struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return false
	}
	return parsed.Status == startingStatus
}

// startingStatus is the status vault-api answers with while it boots.
const startingStatus = "starting"

// IsStarting reports whether err is vault-api's boot answer rather than an
// outage, so the board can say "starting" instead of "unavailable".
func IsStarting(err error) bool {
	var statusErr StatusError
	return stderrors.As(err, &statusErr) && statusErr.Starting
}
