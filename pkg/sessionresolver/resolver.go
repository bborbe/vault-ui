// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package sessionresolver validates session id formats.
package sessionresolver

import "regexp"

var uuidRe = regexp.MustCompile(
	`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`,
)

// IsUUID reports whether value matches the 8-4-4-4-12 hex UUID format.
func IsUUID(value string) bool {
	return uuidRe.MatchString(value)
}
