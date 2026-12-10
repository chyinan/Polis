package maintenance

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPromotionAcceptsDesktopAlongsideGoChange(t *testing.T) {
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
	if err = e.checkBackendChanges(ctx, c, []string{"./internal/sample"}); err != nil {
		t.Fatalf("Go 实质改动随附 desktop/ 文件应放行: %v", err)
	}
}

// The operator allows employees to change any directory: ordinary non-Go
// files are promotable on their own.
func TestPromotionAcceptsNonGoOnlyChanges(t *testing.T) {
	for _, name := range []string{"desktop/src-tauri/src/x.rs", "db/migrations/change.sql", "frontend/src/x.ts"} {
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
