// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package opencodev2

import (
	"reflect"
	"testing"
)

// A session's own rules: set when it's created, replaced, kept by a fork.
func TestSessionPermissions(t *testing.T) {
	ctx, _ := startFake(t)
	deny := []PermissionRule{{Action: "recall_*", Resource: "*", Effect: "deny"}}
	id, err := CreateSession(ctx, t.TempDir(), deny)
	if err != nil || id == "" {
		t.Fatalf("CreateSession: %q, %v", id, err)
	}
	if got, err := SessionPermissions(ctx, id); err != nil || !reflect.DeepEqual(got, deny) {
		t.Fatalf("after create: %v, %v", got, err)
	}
	fork, err := ForkSession(ctx, id)
	if err != nil || fork == id {
		t.Fatalf("ForkSession: %q, %v", fork, err)
	}
	if got, _ := SessionPermissions(ctx, fork); !reflect.DeepEqual(got, deny) {
		t.Errorf("the fork's rules: %v", got)
	}
	if err := SetSessionPermissions(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := SessionPermissions(ctx, id); len(got) != 0 {
		t.Errorf("after clearing: %v", got)
	}
	if _, err := SessionPermissions(ctx, "ses_missing"); err == nil {
		t.Error("a missing session has rules")
	}
}

// The newest completed compaction counts; a failed one doesn't.
func TestLatestCompaction(t *testing.T) {
	ctx, _ := startFake(t)
	if id, err := LatestCompaction(ctx, "ses_compacted"); err != nil || id != "msg_2" {
		t.Errorf("compacted: %q, %v", id, err)
	}
	if id, err := LatestCompaction(ctx, "ses_other"); err != nil || id != "" {
		t.Errorf("never compacted: %q, %v", id, err)
	}
}
