package app

import (
	"context"
	"errors"
	"testing"

	"lanbox/internal/updater"
)

func TestUpdateWrappersWithoutManager(t *testing.T) {
	a := newTestApp(t, "") // newTestApp 不传 EnableUpdate

	if st, ok := a.UpdateState(); ok || st.Supported {
		t.Fatalf("未启用更新时应返回 !ok 且 Supported=false，得到 %+v ok=%v", st, ok)
	}
	if _, err := a.CheckUpdate(context.Background()); !errors.Is(err, updater.ErrNotSupported) {
		t.Fatalf("CheckUpdate err = %v", err)
	}
	if _, err := a.ApplyUpdate(context.Background(), "v9.9.9"); !errors.Is(err, updater.ErrNotSupported) {
		t.Fatalf("ApplyUpdate err = %v", err)
	}
	if _, err := a.RollbackUpdate(); !errors.Is(err, updater.ErrNotSupported) {
		t.Fatalf("RollbackUpdate err = %v", err)
	}
}
