// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"sort"
	"strings"
	"sync"
	"time"

	libtime "github.com/bborbe/time"
)

// DefaultPendingTTL bounds how long a pending write overrides vault-api's rows.
// vault-api reindexes attached vaults periodically (a full rebuild takes ~37s),
// so a write it has not reflected after this long is treated as lost.
const DefaultPendingTTL = 3 * time.Minute

// Item kinds a pending write is recorded under.
const (
	KindTask  = "task"
	KindGoal  = "goal"
	KindTopic = "topic"
)

// PendingFields are the frontmatter values one successful board write set or
// cleared. A nil field was not touched by the write; a non-nil field overrides
// the cached row until vault-api reports the same value. A clear is recorded as
// the zero value ("" or false).
type PendingFields struct {
	Flag            *bool
	Assignee        *string
	Phase           *string
	Status          *string
	ClaudeSessionID *string
}

// merge layers later onto p: a field the later write touched wins.
func (p PendingFields) merge(later PendingFields) PendingFields {
	if later.Flag != nil {
		p.Flag = later.Flag
	}
	if later.Assignee != nil {
		p.Assignee = later.Assignee
	}
	if later.Phase != nil {
		p.Phase = later.Phase
	}
	if later.Status != nil {
		p.Status = later.Status
	}
	if later.ClaudeSessionID != nil {
		p.ClaudeSessionID = later.ClaudeSessionID
	}
	return p
}

func (p PendingFields) empty() bool {
	return p.Flag == nil && p.Assignee == nil && p.Phase == nil && p.Status == nil &&
		p.ClaudeSessionID == nil
}

// OverlayValues are an item's current list values, as vault-api reports them.
type OverlayValues struct {
	Flag            bool
	Assignee        string
	Phase           string
	Status          string
	ClaudeSessionID string
}

type pendingKey struct {
	vault string
	kind  string
	id    string
}

type pendingEntry struct {
	fields    PendingFields
	writtenAt time.Time
}

// Overlay holds board writes that landed on disk but that vault-api's cache
// has not reflected yet. The list path applies it so a refetch does not revert
// the card to the stale pre-write row. A field is dropped once vault-api reports
// the written value; an entry is dropped after its TTL. It is safe for concurrent
// use.
//
// Read-your-writes contract: a read issued right after a board write reflects
// it immediately, even before the task-list rebuild publishes. Recording a write
// bumps this vault's overlay version, which the board folds into its page
// revision and into its task-list body-cache signal vector. The read path
// applies PendingValues to the rows a warm snapshot serves — held rows built
// before the write — so the triggering refetch overlays the written fields
// instead of showing the pre-write value, and the moved signal drops a held body
// so the cache re-renders through that read path. The five overlaid fields
// (flag, assignee, phase, status, claude_session_id) are therefore
// read-your-writes immediately; row identity and the clock-derived fields the
// overlay does not carry still settle on the publish wake-up. Apply is NOT used
// on the read path: its drop-on-match is the build path's settle step against
// vault-api's truth, and a consuming read there would drop the entry on the
// first read of a rebuilt row and let the next rebuild republish the pre-write
// row. The writer's own tab is also covered by its 30 s optimistic entry, but
// that is a client-side bridge, not this guarantee.
type Overlay struct {
	clock libtime.CurrentDateTimeGetter
	ttl   time.Duration

	mu      sync.Mutex
	entries map[pendingKey]pendingEntry
	// outage records whether the source is currently in an outage. While it is,
	// no entry expires: vault-api cannot confirm a write it cannot serve, and
	// dropping the written value would make the card silently show the old one.
	outage bool
	// versions advances per vault whenever that vault's overlaid values change,
	// so a cached snapshot built from them is rebuilt. It is per vault because a
	// write to one vault must not dirty another vault's cached rows: the board
	// folds this into each vault's page revision, and a global counter would
	// force a full rebuild of every selected vault for every write.
	versions map[string]uint64
}

// SetOutage records whether the source is in an outage. While it is, no pending
// entry expires, because vault-api cannot confirm a write while it is down.
// When the outage ends every entry's TTL restarts from the recovery, so the
// reload that follows can still confirm the write before the overlay lapses.
func (o *Overlay) SetOutage(active bool) {
	now := o.clock.Now().Time()
	o.mu.Lock()
	defer o.mu.Unlock()
	if active == o.outage {
		return
	}
	o.outage = active
	if !active {
		for key, entry := range o.entries {
			entry.writtenAt = now
			o.entries[key] = entry
		}
	}
}

// expiredLocked reports whether an entry has outlived its TTL. Entries never
// expire during an outage. The caller holds o.mu.
func (o *Overlay) expiredLocked(entry pendingEntry, now time.Time) bool {
	return !o.outage && now.Sub(entry.writtenAt) >= o.ttl
}

// NewOverlay returns an empty Overlay with the given clock and TTL.
func NewOverlay(clock libtime.CurrentDateTimeGetter, ttl time.Duration) *Overlay {
	return &Overlay{
		clock:    clock,
		ttl:      ttl,
		entries:  map[pendingKey]pendingEntry{},
		versions: map[string]uint64{},
	}
}

// Record stores the fields one write set for (vault, kind, id), merged over
// any still-pending fields of an earlier write to the same item.
func (o *Overlay) Record(vault, kind, id string, fields PendingFields) {
	if fields.empty() {
		return
	}
	now := o.clock.Now().Time()
	key := pendingKey{vault: vault, kind: kind, id: id}
	o.mu.Lock()
	defer o.mu.Unlock()
	if existing, ok := o.entries[key]; ok && !o.expiredLocked(existing, now) {
		fields = existing.fields.merge(fields)
	}
	o.entries[key] = pendingEntry{fields: fields, writtenAt: now}
	o.bumpLocked(vault)
}

// Apply returns values with the item's pending fields laid over them. Fields
// vault-api already reports are dropped, and an expired entry is removed.
func (o *Overlay) Apply(vault, kind, id string, values OverlayValues) OverlayValues {
	key := pendingKey{vault: vault, kind: kind, id: id}
	now := o.clock.Now().Time()
	o.mu.Lock()
	defer o.mu.Unlock()
	entry, ok := o.entries[key]
	if !ok {
		return values
	}
	if o.expiredLocked(entry, now) {
		delete(o.entries, key)
		o.bumpLocked(vault)
		return values
	}
	before := entry.fields
	f := &entry.fields
	if f.Flag != nil {
		if *f.Flag == values.Flag {
			f.Flag = nil
		} else {
			values.Flag = *f.Flag
		}
	}
	applyString(&f.Assignee, &values.Assignee)
	applyString(&f.Phase, &values.Phase)
	applyString(&f.Status, &values.Status)
	applyString(&f.ClaudeSessionID, &values.ClaudeSessionID)
	if f.empty() {
		delete(o.entries, key)
	} else {
		o.entries[key] = entry
	}
	if before != entry.fields {
		o.bumpLocked(vault)
	}
	return values
}

// PendingValues returns values with the item's still-pending fields laid over
// them, WITHOUT consuming them. Unlike Apply — whose drop-on-match is the build
// path's settle step against vault-api's truth — this read never drops a field.
// The task-list read path applies it to rows the build path has already
// overlaid, so a consuming read there would drop the entry on the first read of
// a rebuilt row, and the next rebuild would republish the pre-write row.
//
// An expired entry is purged exactly as Version does — deleting it and bumping
// that vault's version — so a snapshot built while the entry was pending does
// not keep serving the written value after the entry lapses.
func (o *Overlay) PendingValues(vault, kind, id string, values OverlayValues) OverlayValues {
	key := pendingKey{vault: vault, kind: kind, id: id}
	now := o.clock.Now().Time()
	o.mu.Lock()
	defer o.mu.Unlock()
	entry, ok := o.entries[key]
	if !ok {
		return values
	}
	if o.expiredLocked(entry, now) {
		delete(o.entries, key)
		o.bumpLocked(vault)
		return values
	}
	f := entry.fields
	if f.Flag != nil {
		values.Flag = *f.Flag
	}
	if f.Assignee != nil {
		values.Assignee = *f.Assignee
	}
	if f.Phase != nil {
		values.Phase = *f.Phase
	}
	if f.Status != nil {
		values.Status = *f.Status
	}
	if f.ClaudeSessionID != nil {
		values.ClaudeSessionID = *f.ClaudeSessionID
	}
	return values
}

// Version returns the named vault's overlay version, which advances whenever
// that vault's overlaid values change — a record, a field vault-api caught up
// on, or an expiry. It purges every expired entry first, so a cached snapshot
// holding an expired value is rebuilt without it. Purging advances each affected
// vault's own counter, so the expiry is seen by that vault's next read and not
// by an unrelated vault's.
func (o *Overlay) Version(vaultName string) uint64 {
	now := o.clock.Now().Time()
	o.mu.Lock()
	defer o.mu.Unlock()
	for key, entry := range o.entries {
		if o.expiredLocked(entry, now) {
			delete(o.entries, key)
			o.bumpLocked(key.vault)
		}
	}
	return o.versions[vaultKey(vaultName)]
}

// PendingWrite names one overlay entry vault-api has not confirmed: at least
// one pending field still differs from the raw cached row.
type PendingWrite struct {
	Vault string
	Kind  string
	ID    string
}

// PendingWrites returns the overlay entries vault-api has not confirmed: every
// non-expired entry with at least one pending field whose value differs from
// the raw row raw returns. An entry whose raw row is missing is not reported (a
// false alarm is worse), and neither is an entry whose raw row already equals
// every pending field, even when no rebuild has consumed it yet. Entries are
// left untouched — nothing is dropped or expired here — and the result is
// sorted by vault, kind and id. raw must not call back into the Overlay.
func (o *Overlay) PendingWrites(
	raw func(vault, kind, id string) (OverlayValues, bool),
) []PendingWrite {
	now := o.clock.Now().Time()
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]PendingWrite, 0, len(o.entries))
	for key, entry := range o.entries {
		if o.expiredLocked(entry, now) {
			continue
		}
		values, ok := raw(key.vault, key.kind, key.id)
		if !ok || !entry.fields.differs(values) {
			continue
		}
		out = append(out, PendingWrite{Vault: key.vault, Kind: key.kind, ID: key.id})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Vault != out[j].Vault {
			return out[i].Vault < out[j].Vault
		}
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// differs reports whether any pending field's value differs from values.
func (p PendingFields) differs(values OverlayValues) bool {
	if p.Flag != nil && *p.Flag != values.Flag {
		return true
	}
	if p.Assignee != nil && *p.Assignee != values.Assignee {
		return true
	}
	if p.Phase != nil && *p.Phase != values.Phase {
		return true
	}
	if p.Status != nil && *p.Status != values.Status {
		return true
	}
	if p.ClaudeSessionID != nil && *p.ClaudeSessionID != values.ClaudeSessionID {
		return true
	}
	return false
}

// PendingAssignees returns the assignee values pending board writes set for the
// given vaults, plus whether any pending write cleared the assignee (a blank
// value). It purges expired entries first, exactly as Version does, so an
// expired write is not reported. A nil or empty vaults slice covers every vault.
func (o *Overlay) PendingAssignees(vaults []string) ([]string, bool) {
	now := o.clock.Now().Time()
	o.mu.Lock()
	defer o.mu.Unlock()
	for key, entry := range o.entries {
		if o.expiredLocked(entry, now) {
			delete(o.entries, key)
			o.bumpLocked(key.vault)
		}
	}
	wanted := make(map[string]bool, len(vaults))
	for _, vault := range vaults {
		wanted[vaultKey(vault)] = true
	}
	named := make([]string, 0, len(o.entries))
	hasUnassigned := false
	for key, entry := range o.entries {
		if entry.fields.Assignee == nil {
			continue
		}
		if len(wanted) > 0 && !wanted[vaultKey(key.vault)] {
			continue
		}
		value := *entry.fields.Assignee
		if strings.TrimSpace(value) == "" {
			hasUnassigned = true
			continue
		}
		named = append(named, value)
	}
	return named, hasUnassigned
}

// bumpLocked advances the named vault's overlay version. The caller holds the
// mutex. The name is normalised the same way the source's per-vault revisions
// are, so a caller that spells the vault differently still reads the same
// counter.
func (o *Overlay) bumpLocked(vault string) {
	o.versions[vaultKey(vault)]++
}

// Len is the number of items with pending fields.
func (o *Overlay) Len() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.entries)
}

func applyString(pending **string, value *string) {
	if *pending == nil {
		return
	}
	if **pending == *value {
		*pending = nil
		return
	}
	*value = **pending
}
