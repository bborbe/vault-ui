// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing/fstest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/mutations"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

var _ = Describe("session tab routes", func() {
	serve := func(m mutations.Service, kind string, action wrapperapi.SessionTabAction) *httptest.ResponseRecorder {
		router := handler.CreateHTTPRouter(nil, m, fstest.MapFS{}, events.NewHub(), nil, nil, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(
			http.MethodPost, fmt.Sprintf("/api/%ss/My%%20Page/%s?vault=personal", kind, action), nil,
		))
		return rec
	}

	for _, kind := range []string{"task", "goal", "topic"} {
		for _, action := range []wrapperapi.SessionTabAction{
			wrapperapi.SessionTabAttach, wrapperapi.SessionTabDetach,
		} {
			It(fmt.Sprintf("passes a %s %s through", kind, action), func() {
				got := ""
				rec := serve(&fakeMutations{sessionTab: func(
					_ context.Context, vault, kind, id string,
					action wrapperapi.SessionTabAction, sameOrigin bool,
				) error {
					got = fmt.Sprint(vault, "|", kind, "|", id, "|", action, "|", sameOrigin)
					return nil
				}}, kind, action)
				Expect(rec.Code).To(Equal(http.StatusNoContent))
				Expect(got).To(Equal(fmt.Sprintf("personal|%s|My Page|%s|true", kind, action)))
			})
		}
	}

	It("answers the service's refusal with its reason", func() {
		rec := serve(&fakeMutations{sessionTab: func(
			context.Context, string, string, string, wrapperapi.SessionTabAction, bool,
		) error {
			return &mutations.HTTPError{Status: 409, Detail: "the session is not running any more"}
		}}, "task", wrapperapi.SessionTabAttach)
		Expect(rec.Code).To(Equal(http.StatusConflict))
		Expect(rec.Body.String()).To(ContainSubstring("not running any more"))
	})
})
