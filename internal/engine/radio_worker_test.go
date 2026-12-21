package engine

import (
	"context"
	"testing"
)

// A rules-mode KISS row is a delivery target, but it is a Reticulum interface
// rather than a channel: the delivery worker list is built from the interface
// table's channel rows, and the KISS row comes up with the interface manager
// before the dispatcher exists, so no online transition reaches the
// state-change callback either. Without a worker of its own a rule that
// forwards to it queues a delivery that nothing ever picks up: the row sits in
// "queued" and no frame leaves. [MESHSAT-1901]
func TestRulesModeKISSRowGetsItsOwnWorker(t *testing.T) {
	h := setupE2E(t)
	// The row is registered as an interface, enabled, and online: exactly the
	// state a rules-mode KISS row is in when the dispatcher starts.
	h.addInterface(t, "kiss_0", "kiss", true)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if _, ok := h.dispatch.workers["kiss_0"]; ok {
		t.Fatal("worker existed before the start: the test would not prove anything")
	}

	h.dispatch.StartWorker(ctx, "kiss_0", "kiss")

	if _, ok := h.dispatch.workers["kiss_0"]; !ok {
		t.Fatal("no delivery worker for the rules-mode KISS row: a rule forwarding to it would queue a delivery with nothing to send it")
	}
}

// A worker must not be started for a row whose link is switched off: the rule
// keeps its deliveries held instead.
func TestRulesModeKISSRowSwitchedOffGetsNoWorker(t *testing.T) {
	h := setupE2E(t)
	h.addInterface(t, "kiss_0", "kiss", false)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h.dispatch.StartWorker(ctx, "kiss_0", "kiss")

	if _, ok := h.dispatch.workers["kiss_0"]; ok {
		t.Error("a switched-off row got a delivery worker: a delivery would be claimed and sent on a link the operator turned off")
	}
}
