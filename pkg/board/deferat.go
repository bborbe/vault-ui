// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"encoding/json"
	"time"

	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// deferInstant renders a vault defer date as one RFC3339 UTC instant, nil for an
// empty or unreadable value. The page derives the upcoming and deferred marks
// from it, so it goes through parseVaultDate exactly as deferVisibility does.
func deferInstant(value string) *string {
	parsed, ok := parseVaultDate(value)
	if !ok {
		return nil
	}
	return strPtr(parsed.UTC().Format(time.RFC3339Nano))
}

// AddDeferAt adds `defer_at` to the item of one row_changed frame, the same value
// a list response carries. The marks themselves cannot be sent: a frame goes to
// every open page, and each page has its own upcoming window. Another event, a
// deletion or a frame that does not decode is returned as it came.
func AddDeferAt(event string, frame []byte) []byte {
	if event != vaultapi.RowChangedEvent {
		return frame
	}
	var change map[string]json.RawMessage
	if err := json.Unmarshal(frame, &change); err != nil {
		glog.Warningf("row_changed frame without defer_at: %v", err)
		return frame
	}
	var item map[string]json.RawMessage
	if err := json.Unmarshal(change["item"], &item); err != nil || item == nil {
		return frame
	}
	var deferDate *string
	if raw, ok := item["defer_date"]; ok {
		if err := json.Unmarshal(raw, &deferDate); err != nil {
			glog.Warningf("row_changed frame with a non-text defer_date: %v", err)
		}
	}
	var deferAt *string
	if deferDate != nil {
		deferAt = deferInstant(*deferDate)
	}
	var err error
	if item["defer_at"], err = json.Marshal(deferAt); err != nil {
		return frame
	}
	if change["item"], err = json.Marshal(item); err != nil {
		return frame
	}
	out, err := json.Marshal(change)
	if err != nil {
		return frame
	}
	return out
}
