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

func TestPromotionRejectsDesktopOnlyChange(t *testing.T) {
	ctx := context.Background()
	e := newBackendFixture(t)
	w := prepareFixture(t, e)
	if err := e.Write(ctx, w.ID, "desktop/src-tauri/src/x.rs", "fn main() {}\n"); err != nil {
		t.Fatal(err)
	}
	c, err := e.Snapshot(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = e.checkBackendChanges(ctx, c, []string{"./internal/sample"})
	if !errors.Is(err, ErrIneligibleChange) || !strings.Contains(err.Error(), "缺少实质源码变更") {
		t.Fatalf("仅桌面外壳改动应被拒绝并说明原因: %v", err)
	}
}

func TestIneligibleReasonNamesFileInChinese(t *testing.T) {
	ctx := context.Background()
	e := newBackendFixture(t)
	w := prepareFixture(t, e)
	const name = "db/migrations/change.sql"
	if err := e.Write(ctx, w.ID, name, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	c, err := e.Snapshot(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = e.checkBackendChanges(ctx, c, []string{"./internal/sample"})
	if !errors.Is(err, ErrIneligibleChange) || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "超出自动试跑范围") {
		t.Fatalf("原因应写明文件与中文规则: %v", err)
	}
}
