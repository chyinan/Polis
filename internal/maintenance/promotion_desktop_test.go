package maintenance

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// desktop/ changes need a new installer, so the isolated trial rejects them;
// review must reject them too, even alongside a real Go change.
func TestPromotionRejectsDesktopAlongsideGoChange(t *testing.T) {
	ctx := context.Background()
	e := newBackendFixture(t)
	w := prepareFixture(t, e)
	if err := e.Edit(ctx, w.ID, "internal/sample/sample.go", "return 1", "return 2"); err != nil {
		t.Fatal(err)
	}
	if err := e.Write(ctx, w.ID, "desktop/src-tauri/src/x.rs", "fn main() {}\n"); err != nil {
		t.Fatal(err)
	}
	c, err := e.Snapshot(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = e.checkBackendChanges(ctx, c, []string{"./internal/sample"})
	if !errors.Is(err, ErrIneligibleChange) || !strings.Contains(err.Error(), "desktop/src-tauri/src/x.rs") {
		t.Fatalf("desktop/ 文件应以中文原因拒绝并写明文件: %v", err)
	}
}

// Migrations and frontend sources are inside the trial scope on their own.
func TestPromotionAcceptsTrialScopedNonGoChanges(t *testing.T) {
	for _, name := range []string{"db/migrations/change.sql", "frontend/src/x.ts"} {
		ctx := context.Background()
		e := newBackendFixture(t)
		w := prepareFixture(t, e)
		if err := e.Write(ctx, w.ID, name, "x\n"); err != nil {
			t.Fatal(err)
		}
		c, err := e.Snapshot(ctx, w.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err = e.checkBackendChanges(ctx, c, []string{"./internal/sample"}); err != nil {
			t.Fatalf("%s 应可晋升: %v", name, err)
		}
	}
}

func TestIneligibleReasonIsChinese(t *testing.T) {
	ctx := context.Background()
	e := newBackendFixture(t)
	w := prepareFixture(t, e)
	if err := e.Write(ctx, w.ID, "internal/sample/add_test.go", "package sample\n"); err != nil {
		t.Fatal(err)
	}
	c, err := e.Snapshot(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = e.checkBackendChanges(ctx, c, []string{"./internal/sample"})
	if !errors.Is(err, ErrIneligibleChange) || !strings.Contains(err.Error(), "超出自动试跑范围") || !strings.Contains(err.Error(), "缺少实质源码变更") {
		t.Fatalf("只有测试文件的改动应以中文原因拒绝: %v", err)
	}
}
