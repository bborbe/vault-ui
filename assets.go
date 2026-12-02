// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import "embed"

// frontendDist carries the Vite build into the binary, so the served page and
// the shipped assets are always the same bytes. The pattern deliberately omits
// the `all:` prefix: frontend/dist is git-ignored except for its .gitkeep, and
// with `all:` that placeholder alone satisfies the directive — a bare `go build`
// from a checkout without a frontend build would then compile and install a
// binary whose every HTML route 404s while the API keeps answering. Without it,
// the placeholder is not embeddable and such a build fails to compile.
//
//go:embed frontend/dist
var frontendDist embed.FS
