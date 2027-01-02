// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"context"
	"encoding/json"

	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/reconcile"
)

// maxBackgroundReconciles bounds the reconciles open at the wrapper at once.
// Each can start a session, so a burst of flags must not start them all
// together; the rest wait here, where they hold no browser connection.
const maxBackgroundReconciles = 5

// ReconcileResult is the payload of a reconcile_result event: the wrapper's
// answer to the reconcile the board started as RequestID, or why there is none.
type ReconcileResult struct {
	RequestID string              `json:"request_id"`
	Response  *reconcile.Response `json:"response,omitempty"`
	Error     string              `json:"error,omitempty"`
}

// BackgroundReconciler runs a reconcile that outlives the request that asked
// for it and publishes the outcome as a reconcile_result event.
type BackgroundReconciler interface {
	// Start returns at once. Exactly one event follows, whatever the outcome.
	Start(ctx context.Context, requestID, vault, kind, name string, now bool)
}

// NewBackgroundReconciler returns a BackgroundReconciler that publishes on hub.
// poller, when set, refreshes the row states before the event goes out.
func NewBackgroundReconciler(
	client reconcile.Client, hub *events.Hub, poller RowStatePoller,
) BackgroundReconciler {
	return &backgroundReconciler{
		client: client,
		hub:    hub,
		poller: poller,
		slots:  make(chan struct{}, maxBackgroundReconciles),
	}
}

type backgroundReconciler struct {
	client reconcile.Client
	hub    *events.Hub
	poller RowStatePoller
	slots  chan struct{}
}

// Start implements BackgroundReconciler.
func (b *backgroundReconciler) Start(
	ctx context.Context, requestID, vault, kind, name string, now bool,
) {
	go b.run(context.WithoutCancel(ctx), requestID, vault, kind, name, now)
}

func (b *backgroundReconciler) run(
	ctx context.Context, requestID, vault, kind, name string, now bool,
) {
	// A force stop ends a runaway session, so it never waits behind starts.
	if !now {
		b.slots <- struct{}{}
		defer func() { <-b.slots }()
	}
	// The timeout starts here, so time spent waiting for a slot is not counted.
	ctx, cancel := context.WithTimeout(ctx, reconcile.DefaultTimeout)
	defer cancel()
	result := ReconcileResult{RequestID: requestID}
	response, err := b.client.Reconcile(ctx, vault, kind, name, now)
	if err != nil {
		glog.Warningf("background reconcile %s %q in %q: %v", kind, name, vault, err)
		result.Error = err.Error()
	} else {
		result.Response = response
		if b.poller != nil {
			b.poller.RequestRefresh()
		}
	}
	data, err := json.Marshal(result)
	if err != nil {
		glog.Errorf("marshal reconcile result for %s %q in %q: %v", kind, name, vault, err)
		return
	}
	b.hub.Publish(events.Event{Name: events.ReconcileResultEvent, Data: data})
}
