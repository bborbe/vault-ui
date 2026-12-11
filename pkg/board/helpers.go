// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"strings"
	"time"

	libtime "github.com/bborbe/time"
)

// flattenFilter reproduces Python `_flatten_filter`: each repeated value is
// additionally comma-split and trimmed, empty tokens are dropped, and an empty
// result collapses to nil.
func flattenFilter(values []string) []string {
	if values == nil {
		return nil
	}
	flat := make([]string, 0, len(values))
	for _, value := range values {
		for _, token := range strings.Split(value, ",") {
			token = strings.TrimSpace(token)
			if token != "" {
				flat = append(flat, token)
			}
		}
	}
	if len(flat) == 0 {
		return nil
	}
	return flat
}

// flattenAssigneeFilter reproduces Python `_flatten_assignee_filter`: comma-split
// and trimmed, but empty tokens are kept because an empty token matches
// unassigned work.
func flattenAssigneeFilter(values []string) []string {
	if values == nil {
		return nil
	}
	flat := make([]string, 0, len(values))
	for _, value := range values {
		for _, token := range strings.Split(value, ",") {
			flat = append(flat, strings.TrimSpace(token))
		}
	}
	return flat
}

// strPtr returns nil for the empty string, else a pointer to it. vault-cli
// omits empty optional fields, which Python reads as None.
func strPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// parseDateTime renders a vault date as a nullable DateTime, nil for an empty
// or unparseable value. It goes through parseVaultDate so modified_date accepts
// exactly the shapes every other date field accepts.
func parseDateTime(value string) *libtime.DateTime {
	parsed, ok := parseVaultDate(value)
	if !ok {
		return nil
	}
	utc := libtime.DateTime(parsed.UTC())
	return &utc
}

// parseVaultDate accepts every shape a vault file can carry: a date-only value
// (midnight UTC on that date), an RFC3339 datetime, the zone-less datetime
// Obsidian's Properties editor writes ("2026-12-03T18:00:00"), and Go's
// time.Time string form, which the vault-api projects verbatim for unquoted
// YAML values.
//
// Every date field the board reads goes through this one function — defer_date,
// completed_date and modified_date alike — so a new shape is accepted
// everywhere at once and no field can disagree with another about what a date
// is.
//
// The standard shapes are delegated to github.com/bborbe/time. Its ParseTime
// covers date-only, RFC3339, "2006-01-02T15:04Z07:00" and time.DateTime
// ("2006-01-02 15:04:05", space-separated). DateTime's text-unmarshal contract
// is the context-free way in — it is what a YAML or JSON decode uses, and it
// wraps that same layout list. A pure value parse has nothing to cancel, so
// there is no context to thread through six call sites.
func parseVaultDate(value string) (time.Time, bool) {
	if value == "" {
		return time.Time{}, false
	}
	var parsed libtime.DateTime
	if err := parsed.UnmarshalText([]byte(value)); err == nil {
		return parsed.Time().UTC(), true
	}
	// Obsidian's date-time property writes the ISO form with a "T" separator
	// and no offset ("2026-12-03T18:00:00"). time.DateTime's space-separated
	// layout does not match it, so it needs its own. Parsed in local time: a
	// value with no zone is the operator's wall clock, which is how Obsidian
	// displays it. One layout covers fractional seconds too — Go accepts a
	// fractional second in the input even when the layout omits it.
	if parsed, err := time.ParseInLocation("2006-01-02T15:04:05", value, time.Local); err == nil {
		return parsed.UTC(), true
	}
	// An unquoted YAML date reaches the board as Go's time.Time form
	// ("2026-08-27 00:00:00 +0000 UTC"), not RFC3339.
	if parsed, err := time.Parse("2006-01-02 15:04:05.999999999 -0700 MST", value); err == nil {
		return parsed.UTC(), true
	}
	// An unquoted YAML timestamp that carries an offset decodes to a nameless
	// fixed zone, and Go renders a nameless zone by printing the offset in both
	// the numeric and the zone-name position ("2026-12-31 00:00:00 +0100
	// +0100"). The branch above requires a real zone name and rejects that
	// shape.
	if parsed, err := time.Parse("2006-01-02 15:04:05.999999999 -0700 -0700", value); err == nil {
		return parsed.UTC(), true
	}
	return time.Time{}, false
}

// stripWikilink removes a surrounding [[...]] wrapper, mirroring the Python
// goal-name strip.
func stripWikilink(value string) string {
	if strings.HasPrefix(value, "[[") && strings.HasSuffix(value, "]]") {
		return value[2 : len(value)-2]
	}
	return value
}

// stripBrackets removes any leading/trailing square brackets and whitespace,
// mirroring Python `blocker_wikilink.strip("[]").strip()`.
func stripBrackets(value string) string {
	return strings.TrimSpace(strings.Trim(value, "[]"))
}

// pythonQuote reproduces Python urllib.parse.quote with the default safe='/':
// unreserved characters (letters, digits, '_', '.', '-', '~') and '/' are kept,
// everything else is percent-encoded with uppercase hex.
func pythonQuote(value string) string {
	const hex = "0123456789ABCDEF"
	var builder strings.Builder
	for i := 0; i < len(value); i++ {
		b := value[i]
		if isUnreserved(b) {
			builder.WriteByte(b)
			continue
		}
		builder.WriteByte('%')
		builder.WriteByte(hex[b>>4])
		builder.WriteByte(hex[b&0x0f])
	}
	return builder.String()
}

func isUnreserved(b byte) bool {
	switch {
	case b >= 'a' && b <= 'z',
		b >= 'A' && b <= 'Z',
		b >= '0' && b <= '9',
		b == '_', b == '.', b == '-', b == '~', b == '/':
		return true
	default:
		return false
	}
}

// obsidianURL builds the Obsidian deep link, matching the Python shape
// `obsidian://open?vault=<quote(vault)>&file=<quote(file)>`.
func obsidianURL(vaultName, filePath string) string {
	return "obsidian://open?vault=" + pythonQuote(vaultName) + "&file=" + pythonQuote(filePath)
}

// ObsidianURL builds the Obsidian deep link, matching the shape the board's
// cards already emit.
func ObsidianURL(vaultName, filePath string) string { return obsidianURL(vaultName, filePath) }

// hasString reports whether values contains needle (exact match).
func hasString(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}

// completedUntil returns the instant a completed row leaves the Done column,
// or nil when value carries no parseable date — such a row is hidden rather
// than guessed at (never fall back to ModifiedDate; see visibleRow).
//
// One rule for tasks, goals and topics. A finish value is either a date or a
// timestamp, and the two need different windows: `vault-cli goal complete`
// stamps a bare date, which parses to midnight UTC, so an 8h window would drop
// a goal completed this afternoon the moment it closed. A date therefore stays
// for its whole local calendar day; a timestamp stays LookbackHours.
//
// Date versus timestamp is decided by libtime.DateOrDateTime's own convention
// (midnight UTC is a date — it serialises as 2006-01-02), the same type
// vault-cli uses for completed_date, so the board and the writer agree on what
// a date is. A real timestamp at exactly 00:00:00Z gets the whole-day rule.
func completedUntil(value string) *time.Time {
	completedAt := parseFlexibleDate(value)
	if completedAt == nil {
		return nil
	}
	if isDateOnly(*completedAt) {
		year, month, day := completedAt.UTC().Date()
		endOfDay := time.Date(year, month, day+1, 0, 0, 0, 0, time.Local)
		return &endOfDay
	}
	until := completedAt.Add(LookbackHours * time.Hour)
	return &until
}

// completedInWindow reports whether a completed row whose finish value is
// value still belongs in the Done column at now.
func completedInWindow(value string, now time.Time) bool {
	until := completedUntil(value)
	return until != nil && !now.After(*until)
}

// isDateOnly reports whether t is a date rather than a timestamp. It applies
// libtime.DateOrDateTime's own rule — exactly midnight UTC is a date, which is
// why DateOrDateTime renders it as 2006-01-02 — directly on the fields rather
// than by formatting a string: it runs once per completed row on every board
// read, and the speed guard lists 100,000 rows. A test pins the two to agree.
func isDateOnly(t time.Time) bool {
	u := t.UTC()
	return u.Hour() == 0 && u.Minute() == 0 && u.Second() == 0 && u.Nanosecond() == 0
}
