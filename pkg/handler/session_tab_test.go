package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/gorilla/mux"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/mutations"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

var _ = Describe("NewSessionTabHandler", func() {
	serve := func(m mutations.Service, kind string, action wrapperapi.SessionTabAction) *httptest.ResponseRecorder {
		router := mux.NewRouter()
		router.Path("/x/{" + kind + "_id}").Handler(handler.NewSessionTabHandler(m, kind, action))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/x/My%20Page?vault=personal", nil))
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
